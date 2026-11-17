// Package file keeps blobs, and pending blobs, in files in a folder.
package file

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/blob"
)

// A Store keeps each blob in a file named by its key, in a subfolder named by
// the key's first two characters, so no one folder holds them all. It keeps
// each pending blob in a file named by its key in the pending folder, which
// nothing else expires: DeletePendingBlobsPutBefore deletes the old ones.
type Store struct {
	root *os.Root
}

var (
	_ blob.Backend        = (*Store)(nil)
	_ blob.PendingSweeper = (*Store)(nil)
)

// New opens the folder, making it if it isn't there.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("file blob store: make %q: %w", dir, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("file blob store: open %q: %w", dir, err)
	}
	return &Store{root: root}, nil
}

func (s *Store) Close() error {
	return s.root.Close()
}

// blobPath returns the path of the file a key's blob is kept in. A key is
// letters and digits, at least three of them.
func blobPath(key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	return path.Join(key[:2], key), nil
}

// pendingDir is the folder pending blobs are kept in. Its name is longer than
// the two characters of a blob's folder, so the two never meet.
const pendingDir = "pending"

// pendingPath returns the path of the file a key's pending blob is kept in.
func pendingPath(key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	return path.Join(pendingDir, key), nil
}

func checkKey(key string) error {
	if len(key) < 3 {
		return fmt.Errorf("file blob store: key %q is too short", key)
	}
	for _, c := range key {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return fmt.Errorf("file blob store: key %q must be letters and digits", key)
		}
	}
	return nil
}

func (s *Store) PutBlob(_ context.Context, key string, body io.Reader, size int64) error {
	name, err := blobPath(key)
	if err != nil {
		return err
	}
	_, err = s.writeFile(name, body, size)
	return err
}

func (s *Store) PutPendingBlob(_ context.Context, key string, body io.Reader, size int64, sha256 optional.Optional[string]) error {
	name, err := pendingPath(key)
	if err != nil {
		return err
	}
	written, err := s.writeFile(name, body, size)
	if err != nil {
		return err
	}
	if sha256.HasValue() && written != sha256.Value() {
		_ = s.root.Remove(name)
		return fmt.Errorf("%w: file blob store: the body's SHA-256 is %s, not %s", blob.ErrContentMismatch, written, sha256.Value())
	}
	return nil
}

// writeFile writes exactly size bytes of body to the file name, and returns
// their SHA-256 as lowercase hex. The bytes are written to a file beside it,
// and renamed into place once they are whole and on disk, so a write that
// fails partway leaves nothing under the name.
func (s *Store) writeFile(name string, body io.Reader, size int64) (string, error) {
	if err := s.root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return "", err
	}
	partial := name + ".partial"
	f, err := s.root.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, digest), io.LimitReader(body, size+1))
	if err == nil && n > size {
		err = fmt.Errorf("%w: file blob store: the body holds more than %d bytes", blob.ErrContentMismatch, size)
	}
	if err == nil && n < size {
		err = fmt.Errorf("%w: file blob store: the body holds %d bytes, not %d", blob.ErrContentMismatch, n, size)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = s.root.Rename(partial, name)
	}
	if err != nil {
		_ = s.root.Remove(partial)
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func (s *Store) OpenBlob(_ context.Context, key string) (io.ReadCloser, error) {
	name, err := blobPath(key)
	if err != nil {
		return nil, err
	}
	f, err := s.root.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, blob.ErrNotFound
	}
	return f, err
}

func (s *Store) OpenPendingBlob(_ context.Context, key string) (io.ReadCloser, int64, error) {
	name, err := pendingPath(key)
	if err != nil {
		return nil, 0, err
	}
	f, err := s.root.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, blob.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// ClaimPendingBlob links the blob's file to the pending blob's, so the bytes
// are not copied, and reads them once for their digest.
func (s *Store) ClaimPendingBlob(_ context.Context, pendingKey string, key string, maxSize int64) (_ int64, _ string, err error) {
	pending, err := pendingPath(pendingKey)
	if err != nil {
		return 0, "", err
	}
	name, err := blobPath(key)
	if err != nil {
		return 0, "", err
	}
	if err := s.root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return 0, "", err
	}
	// The pending blob may be put again at any time, so what is measured
	// and hashed is the blob it was linked to, which can't change.
	if err := s.root.Link(pending, name); errors.Is(err, fs.ErrNotExist) {
		return 0, "", blob.ErrNotFound
	} else if err != nil {
		return 0, "", err
	}
	defer func() {
		if err != nil {
			_ = s.root.Remove(name)
		}
	}()
	f, err := s.root.Open(name)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, "", err
	}
	if info.Size() > maxSize {
		return 0, "", fmt.Errorf("%w: %d bytes, more than %d", blob.ErrTooLarge, info.Size(), maxSize)
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, f); err != nil {
		return 0, "", err
	}
	return info.Size(), hex.EncodeToString(digest.Sum(nil)), nil
}

func (s *Store) DeletePendingBlob(_ context.Context, key string) error {
	name, err := pendingPath(key)
	if err != nil {
		return err
	}
	if err := s.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// DeletePendingBlobsPutBefore deletes the pending blobs, and the files of puts
// that never finished, last written before t.
func (s *Store) DeletePendingBlobsPutBefore(_ context.Context, t time.Time) error {
	entries, err := fs.ReadDir(s.root.FS(), pendingDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !info.ModTime().Before(t) {
			continue
		}
		if err := s.root.Remove(path.Join(pendingDir, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Store) DeleteBlobs(_ context.Context, keys []string) ([]string, error) {
	var failed []string
	var errs []error
	for _, key := range keys {
		name, err := blobPath(key)
		if err == nil {
			err = s.root.Remove(name)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, key)
			errs = append(errs, err)
		}
	}
	return failed, errors.Join(errs...)
}
