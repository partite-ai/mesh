package filestore

import (
	"context"
	"errors"
	"io"
	"io/fs"
)

// A Namespace names a store: a path of segments, such as
// ["workspaces", "42"]. A store's namespace may sit inside another's, and
// removing a namespace removes every store inside it. A segment may hold any
// characters; a backend escapes them.
type Namespace []string

// Validate checks the namespace has at least one segment, and no empty one.
func (ns Namespace) Validate() error {
	if len(ns) == 0 {
		return errors.New("filestore: a namespace needs at least one segment")
	}
	for _, segment := range ns {
		if segment == "" {
			return errors.New("filestore: a namespace segment can't be empty")
		}
	}
	return nil
}

// FS is an open store's files. Close releases the store; files and folders
// opened from it stay usable until they are closed themselves.
type FS interface {
	fs.FS
	io.Closer
}

// Backend is the pluggable filestore implementation. Open validates the
// namespace, makes its store if it has none, and returns an fs.FS rooted at
// it. The fs.File obtained by calling Open(".") on the returned FS is a
// directory file that satisfies wacogo's OpenAter / MkdirAter / UnlinkAter /
// RmdirAter / StatAter extension interfaces.
//
// RemoveNamespace deletes the namespace's store and every store inside it. A
// namespace with no store is not an error.
type Backend interface {
	Open(ctx context.Context, ns Namespace) (FS, error)
	RemoveNamespace(ctx context.Context, ns Namespace) error
}
