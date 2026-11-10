package filestore

import (
	"context"
	"errors"
	"io/fs"
	"iter"
	"time"
)

type OpenAter interface {
	OpenAt(name string, flag int, perm fs.FileMode) (fs.File, error)
}

type RemoveAter interface {
	RemoveAt(name string) error
}

type UnlinkAter interface {
	UnlinkAt(name string) error
}

type MkdirAter interface {
	MkdirAt(name string, perm fs.FileMode) error
}

type StatAter interface {
	StatAt(name string) (fs.FileInfo, error)
}

// IterateDirFile is a directory that lists its entries in name order,
// starting after a given name, as an S3 listing does.
type IterateDirFile interface {
	IterateDir(after string) iter.Seq2[fs.DirEntry, error]
}

// DownloadLinkOptions describes the link a caller wants. Implementations
// treat TTL as a ceiling — returning a shorter-lived link is fine,
// a longer-lived one is not.
type DownloadLinkOptions struct {
	TTL time.Duration

	// FileName is the name the transfer should land under on the
	// client, offered to it as the Content-Disposition filename.
	FileName string
}

// DownloadLink is a URL that transfers one file's bytes on its own
// authority: whatever credential it needs is inside the URL itself, so
// it can be handed to a process that shares no cookies, headers, or
// session with the client that asked for it.
type DownloadLink struct {
	URL string

	// ExpiresAt is when the URL stops being redeemable. It bounds when a
	// transfer may start, not how long one already underway may run.
	ExpiresAt time.Time
}

// DownloadLinker is the fs.File extension interface for backends that
// mint download URLs themselves.
//
// Implementations must treat opts.TTL as a ceiling, and must not make
// the URL's authorization depend on ambient request state: the whole
// point is that a process holding only the URL can redeem it.
type DownloadLinker interface {
	DownloadLink(ctx context.Context, opts DownloadLinkOptions) (DownloadLink, error)
}

// DownloadLinkIssuer mints a download link for a file.
type DownloadLinkIssuer interface {
	IssueDownloadLink(ctx context.Context, opts DownloadLinkOptions) (DownloadLink, error)
}

// ErrDownloadLinkUnavailable is what a DownloadLinker returns when it
// can't mint a link for this file — an S3 backend with no presigner
// configured, say. DownloadLinkFor treats it as "not this way" and hands
// the file to its fallback, so declining costs the caller nothing.
var ErrDownloadLinkUnavailable = errors.New("filestore: no download link available")
