// Package blob keeps content, such as the bytes of an asset or the code of a
// particle, for the datastores that own it. Each datastore keeps a record of
// every blob it owns: small content in the record itself, and larger content
// in a Backend under a key the record holds.
package blob

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/transfer"
	"github.com/partite-ai/optional"
)

// ErrNotFound is returned for a key with nothing stored under it.
var ErrNotFound = errors.New("blob not found")

// ErrContentMismatch is returned by a Backend for a body that doesn't hold the
// size, or have the digest, it was put with.
var ErrContentMismatch = errors.New("the content doesn't match its size or digest")

// A Backend keeps content outside the database, each under a key a Store
// chose. A key is letters and digits.
//
// It also keeps pending blobs: content an upload put, kept apart from the
// blobs, until a claim copies it into a blob. The backend deletes a pending
// blob a day after it was put, whether or not it was claimed.
type Backend interface {
	// PutBlob stores size bytes read from body under key. It fails if body
	// holds more or fewer than size bytes.
	PutBlob(ctx context.Context, key string, body io.Reader, size int64) error
	// OpenBlob returns ErrNotFound for a key with nothing stored under it.
	// What it returns is a RangeReader when the backend can read the content
	// at any offset cheaply.
	OpenBlob(ctx context.Context, key string) (io.ReadCloser, error)
	// DeleteBlobs deletes what is stored under each of keys. A key with
	// nothing stored under it is skipped. It returns the keys it could not
	// delete, with an error saying why.
	DeleteBlobs(ctx context.Context, keys []string) ([]string, error)

	// PutPendingBlob stores size bytes read from body as the pending blob
	// key. When sha256 is set, as lowercase hex, it fails unless the bytes
	// have that digest.
	PutPendingBlob(ctx context.Context, key string, body io.Reader, size int64, sha256 optional.Optional[string]) error
	// OpenPendingBlob returns the pending blob key and its size, or
	// ErrNotFound for a key with no pending blob.
	OpenPendingBlob(ctx context.Context, key string) (io.ReadCloser, int64, error)
	// ClaimPendingBlob stores the bytes of the pending blob pendingKey under
	// key, and returns their size and their SHA-256 as lowercase hex. It
	// returns ErrTooLarge, and stores nothing, for a pending blob of more
	// than maxSize bytes, and ErrNotFound for a key with no pending blob.
	// The pending blob is kept.
	ClaimPendingBlob(ctx context.Context, pendingKey string, key string, maxSize int64) (int64, string, error)
	// DeletePendingBlob deletes the pending blob key. A key with no pending
	// blob is skipped.
	DeletePendingBlob(ctx context.Context, key string) error
}

// A RangeReader is content that can be read at any offset as cheaply as in
// order, such as a file on local disk. OpenBlob, and a Store's Open, return
// one when they can; a caller that reads out of order, as a zip reader does,
// checks for it with a type assertion.
type RangeReader interface {
	io.ReadCloser
	io.ReaderAt
}

// LinkTTL is how long an upload or download URL stays usable.
const LinkTTL = 5 * time.Minute

// A Linker is a Backend that makes URLs a client puts a pending blob to, or
// reads a blob from, without the bytes passing through the server.
type Linker interface {
	// PendingBlobUploadURL returns a URL that takes a PUT of size bytes as
	// the pending blob key, and the headers the PUT must send. When sha256
	// is set, the bytes must have that digest.
	PendingBlobUploadURL(ctx context.Context, key string, size int64, sha256 optional.Optional[string], ttl time.Duration) (UploadURL, error)
	// BlobDownloadURL returns a URL that a GET reads what is stored under
	// key from.
	BlobDownloadURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// An UploadURL is where a client PUTs a pending blob, with the headers the
// PUT must send.
type UploadURL struct {
	URL     string
	Headers http.Header
}

// A PendingSweeper deletes pending blobs itself, as a backend with no storage
// rule to expire them must.
type PendingSweeper interface {
	// DeletePendingBlobsPutBefore deletes the pending blobs put before t.
	DeletePendingBlobsPutBefore(ctx context.Context, t time.Time) error
}

// A Record is what a datastore keeps of a blob: its size, and either its
// content or the key its content is stored under in the Backend.
type Record struct {
	Size int64
	Data optional.Optional[[]byte]
	Key  optional.Optional[string]
}

// Records keeps the records of one datastore's blobs.
type Records[ID any] interface {
	CreateBlob(ctx context.Context, size int64, data optional.Optional[[]byte], key optional.Optional[string]) (ID, error)
	// GetBlob returns sql.ErrNoRows for an ID with no record.
	GetBlob(ctx context.Context, id ID) (Record, error)
}

// A Store keeps the blobs of one datastore. Content of at most maxInlineSize
// bytes is kept in its record, and larger content in the Backend. URLs to
// content are made by the Backend when it is a Linker, and otherwise are
// transfer URLs this server serves, with the store's content store, from
// NewContentStore, registered on transfers as contentStoreName.
//
// A record is deleted with what owns it, and deleting a record queues the
// key of its content for a Cleanup to delete from the Backend.
type Store[ID any] struct {
	db               *tx.DB
	records          Records[ID]
	backend          Backend
	maxInlineSize    int64
	transfers        *transfer.Service
	contentStoreName string
}

func NewStore[ID any](db *tx.DB, records Records[ID], backend Backend, maxInlineSize int64, transfers *transfer.Service, contentStoreName string) *Store[ID] {
	return &Store[ID]{db: db, records: records, backend: backend, maxInlineSize: maxInlineSize, transfers: transfers, contentStoreName: contentStoreName}
}

// Put stores size bytes read from body, and returns the ID of their record.
// It needs the transaction of ctx, in which the record is written.
func (s *Store[ID]) Put(ctx context.Context, body io.Reader, size int64) (ID, error) {
	var none ID
	if size <= s.maxInlineSize {
		data, err := io.ReadAll(io.LimitReader(body, size+1))
		if err != nil {
			return none, err
		}
		if int64(len(data)) != size {
			return none, fmt.Errorf("blob holds %d bytes or more, not %d", len(data), size)
		}
		return s.records.CreateBlob(ctx, size, optional.Of(data), optional.Uninitialized[string]())
	}

	// The content is put under a random key before its record is written.
	// The Backend isn't part of the transaction, so the content is deleted if
	// writing the record fails, or once it is written, if the transaction
	// rolls back.
	key := rand.Text()
	if err := s.backend.PutBlob(ctx, key, body, size); err != nil {
		return none, err
	}
	deleteContent := func() {
		if _, err := s.backend.DeleteBlobs(context.WithoutCancel(ctx), []string{key}); err != nil {
			log.Error(ctx, "failed to delete the content of a blob that wasn't stored", "error", err)
		}
	}
	id, err := s.records.CreateBlob(ctx, size, optional.Uninitialized[[]byte](), optional.Of(key))
	if err != nil {
		deleteContent()
		return none, err
	}
	if err := s.db.CallAfterRollback(ctx, deleteContent); err != nil {
		deleteContent()
		return none, err
	}
	return id, nil
}

// PutBytes stores data, and returns the ID of its record.
func (s *Store[ID]) PutBytes(ctx context.Context, data []byte) (ID, error) {
	return s.Put(ctx, bytes.NewReader(data), int64(len(data)))
}

// Open returns the content of a blob and its size. It returns ErrNotFound for
// a blob with no record, or whose content is missing from the Backend.
func (s *Store[ID]) Open(ctx context.Context, id ID) (io.ReadCloser, int64, error) {
	h, err := s.OpenHandle(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	return h.Open(ctx)
}

// OpenHandle returns a handle to the content of a blob, or ErrNotFound for a
// blob with no record. It reads the record in the transaction of ctx; the
// handle can be used once that transaction is over.
func (s *Store[ID]) OpenHandle(ctx context.Context, id ID) (*Handle, error) {
	record, err := s.record(ctx, id)
	if err != nil {
		return nil, err
	}
	return &Handle{
		backend:          s.backend,
		transfers:        s.transfers,
		contentStoreName: s.contentStoreName,
		blobID:           id,
		size:             record.Size,
		data:             record.Data,
		key:              record.Key,
	}, nil
}

// PendingBlob returns a handle to the pending blob uploadID. Nothing is read
// until it is used.
func (s *Store[ID]) PendingBlob(uploadID string) *Handle {
	return &Handle{backend: s.backend, transfers: s.transfers, pendingKey: optional.Of(uploadID)}
}

// A Handle refers to the content of a blob or of a pending blob, to open or,
// for a blob, to make a download URL for.
type Handle struct {
	backend          Backend
	transfers        *transfer.Service
	contentStoreName string
	// blobID is the ID of a blob's record, which a download grant names. It
	// is nil for a pending blob.
	blobID any
	// size is set for a blob. A pending blob's size is read when it is
	// opened.
	size int64
	// One of these is set: the content of a blob kept in its record, the key
	// of a blob's content in the Backend, or the key of a pending blob.
	data       optional.Optional[[]byte]
	key        optional.Optional[string]
	pendingKey optional.Optional[string]
}

// Open returns the content and its size, or ErrNotFound when the Backend
// holds no content for the handle. The content is a RangeReader when it can be
// read at any offset cheaply.
func (h *Handle) Open(ctx context.Context) (io.ReadCloser, int64, error) {
	switch {
	case h.key.HasValue():
		content, err := h.backend.OpenBlob(ctx, h.key.Value())
		return content, h.size, err
	case h.pendingKey.HasValue():
		return h.backend.OpenPendingBlob(ctx, h.pendingKey.Value())
	}
	return inlineContent{bytes.NewReader(h.data.Value())}, h.size, nil
}

// DownloadURL returns a URL that a GET reads a blob's content from, for
// LinkTTL. A pending blob is read only by the server, so it has none.
func (h *Handle) DownloadURL(ctx context.Context) (string, error) {
	if h.pendingKey.HasValue() {
		return "", errors.New("a pending blob has no download URL")
	}
	if url, ok, err := h.DirectDownloadURL(ctx); ok || err != nil {
		return url, err
	}
	payload, err := json.Marshal(downloadGrant[any]{BlobID: h.blobID})
	if err != nil {
		return "", err
	}
	url, _, err := h.transfers.GenerateURL(ctx, transfer.Grant{Store: h.contentStoreName, Direction: transfer.DirectionDownload, Payload: payload}, LinkTTL)
	return url, err
}

// DirectDownloadURL returns a URL that a GET reads a blob's content from
// straight out of the Backend, for LinkTTL. It reports false for content only
// the server can serve: a blob kept in its record, a pending blob, or one in a
// Backend that can't make URLs.
func (h *Handle) DirectDownloadURL(ctx context.Context) (string, bool, error) {
	linker, ok := h.backend.(Linker)
	if !ok || !h.key.HasValue() {
		return "", false, nil
	}
	url, err := linker.BlobDownloadURL(ctx, h.key.Value(), LinkTTL)
	return url, err == nil, err
}

// inlineContent is the content of a blob kept in its record.
type inlineContent struct {
	*bytes.Reader
}

func (inlineContent) Close() error { return nil }

// CreatePendingUpload returns a target that takes size bytes as a new pending
// blob, of the digest sha256 when it is set, as lowercase hex. Nothing is
// stored until the bytes are put.
func (s *Store[ID]) CreatePendingUpload(size int64, sha256 optional.Optional[string]) *PendingUploadTarget {
	return &PendingUploadTarget{backend: s.backend, transfers: s.transfers, contentStoreName: s.contentStoreName, key: rand.Text(), size: size, sha256: sha256}
}

// A PendingUploadTarget is where the bytes of an upload are put, as a pending
// blob a Claim takes later.
type PendingUploadTarget struct {
	backend          Backend
	transfers        *transfer.Service
	contentStoreName string
	key              string
	size             int64
	sha256           optional.Optional[string]
}

// ID is what names the upload to Claim and PendingBlob.
func (t *PendingUploadTarget) ID() string {
	return t.key
}

// Put stores body as the pending blob. It fails unless body holds the size
// and digest the target was made with.
func (t *PendingUploadTarget) Put(ctx context.Context, body io.Reader) error {
	return t.backend.PutPendingBlob(ctx, t.key, io.LimitReader(body, t.size+1), t.size, t.sha256)
}

// UploadURL returns a URL that takes a PUT of the bytes, the headers the PUT
// must send, and when the URL expires.
func (t *PendingUploadTarget) UploadURL(ctx context.Context) (UploadURL, time.Time, error) {
	expiresAt := time.Now().Add(LinkTTL)
	if linker, ok := t.backend.(Linker); ok {
		upload, err := linker.PendingBlobUploadURL(ctx, t.key, t.size, t.sha256, LinkTTL)
		return upload, expiresAt, err
	}
	payload, err := json.Marshal(uploadGrant{UploadID: t.key, Size: t.size, SHA256: t.sha256.Value()})
	if err != nil {
		return UploadURL{}, time.Time{}, err
	}
	url, expiresAt, err := t.transfers.GenerateURL(ctx, transfer.Grant{Store: t.contentStoreName, Direction: transfer.DirectionUpload, Payload: payload}, LinkTTL)
	return UploadURL{URL: url, Headers: http.Header{}}, expiresAt, err
}

// Copy stores a copy of a blob's content, and returns the ID of the new
// record. Content in the Backend is copied under a key of its own.
func (s *Store[ID]) Copy(ctx context.Context, id ID) (ID, error) {
	var none ID
	record, err := s.record(ctx, id)
	if err != nil {
		return none, err
	}
	if !record.Key.HasValue() {
		return s.PutBytes(ctx, record.Data.Value())
	}
	content, err := s.backend.OpenBlob(ctx, record.Key.Value())
	if err != nil {
		return none, err
	}
	defer content.Close()
	return s.Put(ctx, content, record.Size)
}

// record returns ErrNotFound for an ID with no record.
func (s *Store[ID]) record(ctx context.Context, id ID) (Record, error) {
	record, err := s.records.GetBlob(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	return record, err
}

// ErrTooLarge is returned for content larger than the reader or claimer
// allows.
var ErrTooLarge = errors.New("blob is too large")

// Claim makes the pending blob pendingKey the content of a new record, and
// returns the record's ID and the content's SHA-256 as lowercase hex. It
// refuses content of more than maxSize bytes. It needs the transaction of ctx,
// in which the record is written.
//
// The content is copied into a blob of its own in the backend, whatever its
// size, so it is never read through the server; it is deleted again if the
// transaction rolls back. Once the transaction commits, the pending blob is
// deleted; until then it stays, so a claim that rolls back can be made again.
func (s *Store[ID]) Claim(ctx context.Context, pendingKey string, maxSize int64) (ID, string, error) {
	var none ID
	key := rand.Text()
	size, digest, err := s.backend.ClaimPendingBlob(ctx, pendingKey, key, maxSize)
	if err != nil {
		return none, "", err
	}
	deleteContent := func() {
		if _, err := s.backend.DeleteBlobs(context.WithoutCancel(ctx), []string{key}); err != nil {
			log.Error(ctx, "failed to delete the content of a blob that wasn't stored", "error", err)
		}
	}
	id, err := s.records.CreateBlob(ctx, size, optional.Uninitialized[[]byte](), optional.Of(key))
	if err != nil {
		deleteContent()
		return none, "", err
	}
	if err := s.db.CallAfterRollback(ctx, deleteContent); err != nil {
		deleteContent()
		return none, "", err
	}
	if err := s.ReleasePending(ctx, pendingKey); err != nil {
		return none, "", err
	}
	return id, digest, nil
}

// ReadLimited returns the content of a blob, or ErrTooLarge when it holds more
// than max bytes, without reading it.
func (s *Store[ID]) ReadLimited(ctx context.Context, id ID, max int64) ([]byte, error) {
	record, err := s.record(ctx, id)
	if err != nil {
		return nil, err
	}
	if record.Size > max {
		return nil, fmt.Errorf("%w: %d bytes, more than %d", ErrTooLarge, record.Size, max)
	}
	if !record.Key.HasValue() {
		return record.Data.Value(), nil
	}
	content, err := s.backend.OpenBlob(ctx, record.Key.Value())
	if err != nil {
		return nil, err
	}
	defer content.Close()
	return io.ReadAll(io.LimitReader(content, max+1))
}

// ReadPendingLimited returns the content of the pending blob uploadID, or
// ErrTooLarge when it holds more than max bytes, without reading it.
func (s *Store[ID]) ReadPendingLimited(ctx context.Context, uploadID string, max int64) ([]byte, error) {
	content, size, err := s.PendingBlob(uploadID).Open(ctx)
	if err != nil {
		return nil, err
	}
	defer content.Close()
	if size > max {
		return nil, fmt.Errorf("%w: %d bytes, more than %d", ErrTooLarge, size, max)
	}
	return io.ReadAll(io.LimitReader(content, max+1))
}

// ReleasePending deletes the pending blob uploadID once the transaction of ctx
// commits. If the transaction rolls back, the pending blob stays.
func (s *Store[ID]) ReleasePending(ctx context.Context, uploadID string) error {
	return s.db.CallAfterCommit(ctx, func() {
		if err := s.backend.DeletePendingBlob(context.WithoutCancel(ctx), uploadID); err != nil {
			log.Error(ctx, "failed to delete a released pending blob; it expires on its own", "error", err)
		}
	})
}
