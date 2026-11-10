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

// Open implements filestore.Backend. A conversation-scoped store is listed
// under its conversation before its folder is made, so a conversation's
// list never misses a store that has files.
func (b *Backend) Open(ctx context.Context, desc filestore.Description) (filestore.FS, error) {
	if err := desc.Validate(); err != nil {
		return nil, err
	}
	if desc.Scope == filestore.ScopeConversation {
		listing := filepath.Join("conversations", escapePathSegment(desc.ConversationID), escapePathSegment(desc.Name))
		if err := b.root.MkdirAll(listing, 0o755); err != nil {
			return nil, fmt.Errorf("filestore disk: mkdir %q: %w", listing, err)
		}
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

// storeSubpath returns the store's folder under the backend root, with
// untrusted Name / ConversationID segments percent-escaped:
// workspaces/<name>/global or workspaces/<name>/conversations/<conversation>.
func storeSubpath(desc filestore.Description) string {
	workspaceDir := filepath.Join("workspaces", escapePathSegment(desc.Name))
	switch desc.Scope {
	case filestore.ScopeGlobal:
		return filepath.Join(workspaceDir, "global")
	case filestore.ScopeConversation:
		return filepath.Join(workspaceDir, "conversations", escapePathSegment(desc.ConversationID))
	}
	return ""
}

func (b *Backend) RemoveWorkspace(ctx context.Context, name string) error {
	if name == "" {
		return fmt.Errorf("filestore disk: RemoveWorkspace: name is required")
	}
	return b.removeAll(filepath.Join("workspaces", escapePathSegment(name)))
}

// RemoveConversation removes the conversation's folder in each workspace
// listed under conversations/<conversation>, then the list itself.
func (b *Backend) RemoveConversation(ctx context.Context, conversationID string) error {
	if conversationID == "" {
		return fmt.Errorf("filestore disk: RemoveConversation: conversation id is required")
	}
	conversation := escapePathSegment(conversationID)
	listing := filepath.Join("conversations", conversation)
	entries, err := fs.ReadDir(b.root.FS(), listing)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("filestore disk: RemoveConversation: list %q: %w", listing, err)
	}
	for _, e := range entries {
		if err := b.removeAll(filepath.Join("workspaces", e.Name(), "conversations", conversation)); err != nil {
			return err
		}
	}
	return b.removeAll(listing)
}

// removeAll deletes a path tree under the backend root. A missing path is
// not an error.
func (b *Backend) removeAll(rel string) error {
	if err := b.root.RemoveAll(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("filestore disk: rm %q: %w", rel, err)
	}
	return nil
}
