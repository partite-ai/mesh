// Package filetransfer issues short-lived, unguessable URLs for reading a
// single file out of a Workspace, or for making one in it.
//
// A link is self-authorizing: everything needed to redeem it
// lives in the URL, and nothing about the client that redeems it is
// examined. That is what lets a GraphQL client fetch a link and hand it
// straight to a separate process — a browser's download manager, curl, a
// job runner — that shares no cookies, headers, or
// session with it. The URL is therefore a bearer credential, and the two
// things keeping it safe are that it cannot be guessed and that it stops
// working within minutes.
//
// There are two ways to produce a download link. When the backing fs.File
// implements filestore.DownloadLinker, the backend mints the URL itself —
// an S3-backed file returns a presigned URL, and the bytes never transit
// this process. Otherwise Issuer records a Grant and returns a URL
// pointing at the download handler in filestore/filetransfer, which this
// package's grant stores plug into. An upload link is always a Grant
// redeemed by the upload handler there, so the file is written through the
// file store. That fallback needs nothing from the backend
// beyond a plain fs.FS, so every workspace can serve downloads whether
// or not its filestore knows how.
package filetransfer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"time"

	"github.com/partite-ai/mesh/pkg/filestore"
	fstransfer "github.com/partite-ai/mesh/pkg/filestore/filetransfer"
	"github.com/partite-ai/mesh/pkg/workspace"
)

// DefaultTTL is how long a link stays redeemable. Long enough to cover a
// GraphQL round trip plus the hand-off to whatever performs the
// transfer, short enough that a URL leaked into a log or a referrer
// header is stale before anyone reads it. Expiry bounds when a transfer
// may *start*; one already in flight runs to completion.
const DefaultTTL = 2 * time.Minute

// DownloadLink is a download URL plus what a client needs to present it.
type DownloadLink struct {
	URL       string
	ExpiresAt time.Time
	FileName  string

	// SizeBytes is the file's size when the filestore reports one, and
	// nil when it doesn't.
	SizeBytes *int64
}

// Issuer mints download and upload links for workspace files.
type Issuer struct {
	grants GrantStore
	ttl    time.Duration
}

func NewIssuer(grants GrantStore, ttl time.Duration) *Issuer {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Issuer{grants: grants, ttl: ttl}
}

// Issue returns a link that downloads filePath out of wsp. baseURL is
// the absolute root of the server handling this request, used to make
// the fallback URL absolute; it is unused when the filestore mints its
// own link.
//
// filePath must name a regular file. Directories are rejected rather
// than silently producing a link that serves nothing.
func (i *Issuer) IssueDownload(ctx context.Context, wsp *workspace.Workspace, access workspace.AccessContext, filePath string, baseURL *url.URL) (DownloadLink, error) {
	if !fs.ValidPath(filePath) || filePath == "." {
		return DownloadLink{}, errors.New("download: invalid file path")
	}

	wsFS, err := wsp.FS(ctx, access)
	if err != nil {
		return DownloadLink{}, err
	}
	defer wsFS.Close()

	f, err := wsFS.Open(filePath)
	if err != nil {
		return DownloadLink{}, err
	}
	defer f.Close()

	fileName := path.Base(filePath)

	var sizeBytes *int64
	if info, err := f.Stat(); err == nil {
		if info.IsDir() {
			return DownloadLink{}, fmt.Errorf("download: %q is a folder", filePath)
		}
		size := info.Size()
		sizeBytes = &size
	}

	opts := filestore.DownloadLinkOptions{TTL: i.ttl, FileName: fileName}
	link, err := filestore.DownloadLinkFor(ctx, f, opts, &grantIssuer{
		grants:  i.grants,
		baseURL: baseURL,
		grant: Grant{
			WorkspaceID:    wsp.ID,
			ConversationID: access.ConversationID,
			Path:           filePath,
		},
	})
	if err != nil {
		return DownloadLink{}, err
	}

	return DownloadLink{
		URL:       link.URL,
		ExpiresAt: link.ExpiresAt,
		FileName:  fileName,
		SizeBytes: sizeBytes,
	}, nil
}

// UploadLink is an upload URL and when it stops being redeemable.
type UploadLink struct {
	URL       string
	ExpiresAt time.Time
}

// IssueUpload returns a link that makes filePath in wsp from the bytes PUT
// to it. The file's folder must exist, and the file must not.
func (i *Issuer) IssueUpload(ctx context.Context, wsp *workspace.Workspace, access workspace.AccessContext, filePath string, baseURL *url.URL) (UploadLink, error) {
	if !fs.ValidPath(filePath) || filePath == "." {
		return UploadLink{}, errors.New("upload: invalid file path")
	}
	// Only reachable for a request that arrived over HTTP, since the URL
	// has to name the host the caller can reach the handler on.
	if baseURL == nil {
		return UploadLink{}, errors.New("upload: cannot build an absolute upload URL for this request")
	}

	wsFS, err := wsp.FS(ctx, access)
	if err != nil {
		return UploadLink{}, err
	}
	defer wsFS.Close()

	folder, err := fs.Stat(wsFS, path.Dir(filePath))
	if err != nil {
		return UploadLink{}, err
	}
	if !folder.IsDir() {
		return UploadLink{}, fmt.Errorf("upload: %q is not a folder", path.Dir(filePath))
	}
	if _, err := fs.Stat(wsFS, filePath); err == nil {
		return UploadLink{}, fmt.Errorf("upload: %q already exists", filePath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return UploadLink{}, err
	}

	token, expiresAt, err := i.grants.Issue(ctx, Grant{
		WorkspaceID:    wsp.ID,
		ConversationID: access.ConversationID,
		Path:           filePath,
		Upload:         true,
	}, i.ttl)
	if err != nil {
		return UploadLink{}, err
	}
	return UploadLink{URL: fstransfer.UploadURL(baseURL, token), ExpiresAt: expiresAt}, nil
}

// grantIssuer is the fallback half of filestore.DownloadLinkFor: it
// records a grant and points the URL at the filestore/filetransfer
// download handler, which streams the file the grant store opens for it.
// This is the path that needs nothing from the filestore beyond a plain
// fs.FS, so it works for every workspace whether or not its backend can
// sign its own URLs.
type grantIssuer struct {
	grants  GrantStore
	baseURL *url.URL
	grant   Grant
}

var _ filestore.DownloadLinkIssuer = (*grantIssuer)(nil)

func (g *grantIssuer) IssueDownloadLink(ctx context.Context, opts filestore.DownloadLinkOptions) (filestore.DownloadLink, error) {
	// Only reachable for a request that arrived over HTTP, since the URL
	// has to name the host the caller can reach the handler on.
	if g.baseURL == nil {
		return filestore.DownloadLink{}, errors.New("download: cannot build an absolute download URL for this request")
	}

	token, expiresAt, err := g.grants.Issue(ctx, g.grant, opts.TTL)
	if err != nil {
		return filestore.DownloadLink{}, err
	}

	return filestore.DownloadLink{
		URL:       fstransfer.DownloadURL(g.baseURL, token),
		ExpiresAt: expiresAt,
	}, nil
}
