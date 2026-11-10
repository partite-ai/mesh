package filestore

import (
	"context"
	"errors"
	"io"
	"io/fs"
)

// Scope discriminates a filestore's lifetime/visibility.
type Scope int

const (
	ScopeGlobal Scope = iota + 1
	ScopeConversation
)

// Description identifies which filestore to open. ConversationID is
// required when Scope is ScopeConversation and must be empty otherwise.
type Description struct {
	Name           string
	Scope          Scope
	ConversationID string
}

// Validate checks logical invariants. It does not validate the
// characters in Name or ConversationID; the disk backend escapes those.
func (d Description) Validate() error {
	if d.Name == "" {
		return errors.New("filestore: name is required")
	}
	switch d.Scope {
	case ScopeGlobal:
	case ScopeConversation:
		if d.ConversationID == "" {
			return errors.New("filestore: ConversationID required for conversation scope")
		}
	default:
		return errors.New("filestore: unknown scope")
	}
	return nil
}

// FS is an open store's files. Close releases the store; files and folders
// opened from it stay usable until they are closed themselves.
type FS interface {
	fs.FS
	io.Closer
}

// Backend is the pluggable filestore implementation. Open validates
// desc, ensures the backing directory tree exists, and returns an
// fs.FS rooted at it. The fs.File obtained by calling Open(".") on
// the returned FS is a directory file that satisfies wacogo's
// OpenAter / MkdirAter / UnlinkAter / RmdirAter / StatAter extension
// interfaces.
//
// RemoveWorkspace deletes every store with the given name, global and
// per conversation. RemoveConversation deletes the stores of every
// conversation-scoped workspace for one conversation. A missing store is
// not an error for either.
type Backend interface {
	Open(ctx context.Context, desc Description) (FS, error)
	RemoveWorkspace(ctx context.Context, name string) error
	RemoveConversation(ctx context.Context, conversationID string) error
}
