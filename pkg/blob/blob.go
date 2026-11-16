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
	"errors"
	"fmt"
	"io"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/optional"
)

// ErrNotFound is returned for a key with nothing stored under it.
var ErrNotFound = errors.New("blob not found")

// A Backend keeps content outside the database, each under a key a Store
// chose.
type Backend interface {
	// PutBlob stores size bytes read from body under key. It fails if body
	// holds more or fewer than size bytes.
	PutBlob(ctx context.Context, key string, body io.Reader, size int64) error
	// OpenBlob returns ErrNotFound for a key with nothing stored under it.
	OpenBlob(ctx context.Context, key string) (io.ReadCloser, error)
	// DeleteBlobs deletes what is stored under each of keys. A key with
	// nothing stored under it is skipped. It returns the keys it could not
	// delete, with an error saying why.
	DeleteBlobs(ctx context.Context, keys []string) ([]string, error)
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
// bytes is kept in its record, and larger content in the Backend.
//
// A record is deleted with what owns it, and deleting a record queues the
// key of its content for a Cleanup to delete from the Backend.
type Store[ID any] struct {
	db            *tx.DB
	records       Records[ID]
	backend       Backend
	maxInlineSize int64
}

func NewStore[ID any](db *tx.DB, records Records[ID], backend Backend, maxInlineSize int64) *Store[ID] {
	return &Store[ID]{db: db, records: records, backend: backend, maxInlineSize: maxInlineSize}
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

// Open returns the content of a blob. It returns ErrNotFound for a blob with
// no record, or whose content is missing from the Backend.
func (s *Store[ID]) Open(ctx context.Context, id ID) (io.ReadCloser, error) {
	record, err := s.record(ctx, id)
	if err != nil {
		return nil, err
	}
	if record.Key.HasValue() {
		return s.backend.OpenBlob(ctx, record.Key.Value())
	}
	return io.NopCloser(bytes.NewReader(record.Data.Value())), nil
}

// ReadAll returns the content of a blob.
func (s *Store[ID]) ReadAll(ctx context.Context, id ID) ([]byte, error) {
	record, err := s.record(ctx, id)
	if err != nil {
		return nil, err
	}
	if !record.Key.HasValue() {
		return record.Data.Value(), nil
	}
	content, err := s.backend.OpenBlob(ctx, record.Key.Value())
	if err != nil {
		return nil, err
	}
	defer content.Close()
	return io.ReadAll(content)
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

func (s *Store[ID]) record(ctx context.Context, id ID) (Record, error) {
	record, err := s.records.GetBlob(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	return record, err
}
