// Package file keeps the bytes of assets in files in a folder.
package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/partite-ai/mesh/pkg/asset"
)

// A Store keeps each blob in a file named by its key, in a subfolder named by
// the key's first two characters, so no one folder holds them all.
type Store struct {
	root *os.Root
}

var _ asset.BlobStore = (*Store)(nil)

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
	if len(key) < 3 {
		return "", fmt.Errorf("file blob store: key %q is too short", key)
	}
	for _, c := range key {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return "", fmt.Errorf("file blob store: key %q must be letters and digits", key)
		}
	}
	return path.Join(key[:2], key), nil
}

func (s *Store) PutBlob(_ context.Context, key string, body io.Reader, size int64) error {
	name, err := blobPath(key)
	if err != nil {
		return err
	}
	// The blob is written to a file beside its own, and renamed into place
	// once it is whole and on disk, so one that fails partway leaves nothing
	// under its key.
	if err := s.root.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	partial := name + ".partial"
	f, err := s.root.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err := writeBlob(f, body, size); err != nil {
		_ = f.Close()
		_ = s.root.Remove(partial)
		return err
	}
	if err := f.Close(); err != nil {
		_ = s.root.Remove(partial)
		return err
	}
	if err := s.root.Rename(partial, name); err != nil {
		_ = s.root.Remove(partial)
		return err
	}
	return nil
}

// writeBlob copies exactly size bytes of body to f, and syncs f.
func writeBlob(f *os.File, body io.Reader, size int64) error {
	n, err := io.Copy(f, io.LimitReader(body, size+1))
	if err != nil {
		return err
	}
	if n > size {
		return fmt.Errorf("file blob store: the body holds more than %d bytes", size)
	}
	if n < size {
		return fmt.Errorf("file blob store: the body holds %d bytes, not %d", n, size)
	}
	return f.Sync()
}

func (s *Store) OpenBlob(_ context.Context, key string) (io.ReadCloser, error) {
	name, err := blobPath(key)
	if err != nil {
		return nil, err
	}
	f, err := s.root.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, asset.ErrNotFound
	}
	return f, err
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
