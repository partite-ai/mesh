package disk

import (
	"context"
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

// Open implements filestore.Backend.
func (b *Backend) Open(ctx context.Context, desc filestore.Description) (filestore.FS, error) {
	if err := desc.Validate(); err != nil {
		return nil, err
	}
	rel := storeSubpath(desc)
	if err := b.root.MkdirAll(rel, 0o755); err != nil {
		return nil, fmt.Errorf("filestore disk: mkdir %q: %w", rel, err)
	}
	storeRoot, err := b.root.OpenRoot(rel)
	if err != nil {
		return nil, fmt.Errorf("filestore disk: open store root %q: %w", rel, err)
	}
	return &storeFS{root: storeRoot}, nil
}

// storeSubpath returns the per-store path under the backend root, with
// untrusted Name / ConversationID segments percent-escaped.
func storeSubpath(desc filestore.Description) string {
	name := escapePathSegment(desc.Name)
	switch desc.Scope {
	case filestore.ScopeGlobal:
		return filepath.Join("global", name)
	case filestore.ScopeConversation:
		return filepath.Join("conversations", escapePathSegment(desc.ConversationID), name)
	}
	return ""
}

// Remove implements filestore.Backend. Global scope deletes
// <root>/global/<name>; conversation scope walks <root>/conversations/*
// and deletes <root>/conversations/<conv>/<name> under each (since the
// caller doesn't know which conversations created data). Missing
// directories are not errors. All deletions go through *os.Root, so
// nothing outside the backend root is reachable.
func (b *Backend) Remove(ctx context.Context, desc filestore.Description) error {
	if desc.Name == "" {
		return fmt.Errorf("filestore disk: Remove: name is required")
	}
	switch desc.Scope {
	case filestore.ScopeGlobal:
		return b.removeOne(storeSubpath(desc))
	case filestore.ScopeConversation:
		name := escapePathSegment(desc.Name)
		// List conversations/* via the root-confined FS view.
		entries, err := fs.ReadDir(b.root.FS(), "conversations")
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("filestore disk: Remove: list conversations: %w", err)
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			rel := filepath.Join("conversations", e.Name(), name)
			if err := b.removeOne(rel); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("filestore disk: Remove: unknown scope %d", desc.Scope)
	}
}

func (b *Backend) RemoveConversation(ctx context.Context, conversationID string) error {
	if conversationID == "" {
		return fmt.Errorf("filestore disk: RemoveConversation: conversation id is required")
	}
	return b.removeOne(filepath.Join("conversations", escapePathSegment(conversationID)))
}

// removeOne deletes a path tree under the backend root via os.Root.
// Missing path is silently OK.
func (b *Backend) removeOne(rel string) error {
	if err := b.root.RemoveAll(rel); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("filestore disk: Remove: rm %q: %w", rel, err)
	}
	return nil
}
