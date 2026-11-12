package disk

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/partite-ai/mesh/pkg/filestore"
)

// Backend is the disk-backed filestore. It owns an *os.Root opened at
// the configured root directory; every Open call materializes the
// per-store subdirectory under that root.
type Backend struct {
	root    *os.Root
	rootDir string
}

var _ filestore.Backend = (*Backend)(nil)

// New opens (creating if missing) the root directory and returns a
// Backend that places all stores under it.
func New(rootDir string) (*Backend, error) {
	if rootDir == "" {
		return nil, fmt.Errorf("filestore disk: rootDir is required")
	}
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		return nil, fmt.Errorf("filestore disk: mkdir root %q: %w", rootDir, err)
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, fmt.Errorf("filestore disk: open root %q: %w", rootDir, err)
	}
	return &Backend{root: root, rootDir: rootDir}, nil
}

// Close releases the root file descriptor.
func (b *Backend) Close() error {
	if b.root == nil {
		return nil
	}
	return b.root.Close()
}

func (b *Backend) Open(ctx context.Context, ns filestore.Namespace) (filestore.FS, error) {
	if err := ns.Validate(); err != nil {
		return nil, err
	}
	rel := namespacePath(ns)
	if err := b.root.MkdirAll(rel, 0o755); err != nil {
		return nil, fmt.Errorf("filestore disk: mkdir %q: %w", rel, err)
	}
	storeRoot, err := b.root.OpenRoot(rel)
	if err != nil {
		return nil, fmt.Errorf("filestore disk: open store root %q: %w", rel, err)
	}
	return &storeFS{root: storeRoot}, nil
}

func (b *Backend) RemoveNamespace(ctx context.Context, ns filestore.Namespace) error {
	if err := ns.Validate(); err != nil {
		return err
	}
	rel := namespacePath(ns)
	if err := b.root.RemoveAll(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("filestore disk: rm %q: %w", rel, err)
	}
	return nil
}

// namespacePath returns the namespace's folder under the backend root, with
// each segment percent-escaped.
func namespacePath(ns filestore.Namespace) string {
	segments := make([]string, len(ns))
	for i, segment := range ns {
		segments[i] = escapePathSegment(segment)
	}
	return filepath.Join(segments...)
}
