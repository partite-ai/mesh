// Package filetransfer downloads files from any file store, and uploads
// files to one, over HTTP, addressed by a short-lived bearer token rather
// than by path.
//
// The token is the entire credential. Nothing about the client redeeming
// it is examined — no cookie, header, or session — which is what lets
// whoever asked for the link hand it to a separate process that shares
// none of those. The defenses are that a token cannot be guessed and that
// it stops working within minutes; supplying both is the grant store's job.
//
// The package knows nothing about where the files come from. A caller
// implements DownloadGrantStore and UploadGrantStore to say what a token
// resolves to, mounts DownloadHandler and UploadHandler, and builds link
// URLs with DownloadURL and UploadURL.
package filetransfer

import (
	"context"
	"io/fs"
	"net/url"
)

// DownloadMountPath and UploadMountPath are where DownloadHandler and
// UploadHandler have to be mounted for the URLs DownloadURL and UploadURL
// build to resolve. The token occupies the segment after each.
const (
	DownloadMountPath = "/file-downloads"
	UploadMountPath   = "/file-uploads"
)

// tokenPathValue names the ServeMux wildcard carrying the token.
const tokenPathValue = "token"

// DownloadGrantStore resolves a download token to the file it grants access
// to.
//
// RedeemDownload returns false for a token that is unknown, expired, or no
// longer resolvable — the caller can't tell those apart, and neither can
// DownloadHandler, which renders all of them as "not found".
// Implementations enforce expiry themselves; DownloadHandler serves
// whatever it is handed.
//
// Redemption is not single-use: a download process may retry a dropped
// transfer or issue several ranged requests against one URL. Expiry, not a
// use count, is what bounds a link.
//
// The returned file belongs to the caller, which closes it.
type DownloadGrantStore interface {
	RedeemDownload(ctx context.Context, token string) (fs.File, bool)
}

// UploadGrantStore resolves an upload token to where its file is written: the
// folder, opened in the file store, and the name of the file to make in it.
//
// RedeemUpload returns false for a token that is unknown, expired, or no
// longer resolvable; UploadHandler renders all of them as "not found". The
// returned folder belongs to the caller, which closes it.
type UploadGrantStore interface {
	RedeemUpload(ctx context.Context, token string) (dir fs.File, name string, ok bool)
}

// DownloadURL builds the absolute URL that redeems a download token
// against a DownloadHandler mounted at DownloadMountPath under baseURL.
func DownloadURL(baseURL *url.URL, token string) string {
	return baseURL.JoinPath(DownloadMountPath, token).String()
}

// UploadURL builds the absolute URL that redeems an upload token against an
// UploadHandler mounted at UploadMountPath under baseURL.
func UploadURL(baseURL *url.URL, token string) string {
	return baseURL.JoinPath(UploadMountPath, token).String()
}
