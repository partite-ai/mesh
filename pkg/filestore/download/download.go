// Package download serves files out of any fs.FS over HTTP, addressed by
// a short-lived bearer token rather than by path.
//
// The token is the entire credential. Nothing about the client
// redeeming it is examined — no cookie, header, or session — which is
// what lets whoever asked for the link hand it to a separate download
// process that shares none of those. The defenses are that a token
// cannot be guessed and that it stops working within minutes; supplying
// both is the GrantStore's job.
//
// The package knows nothing about where the files come from. A caller
// implements GrantStore to say what a token resolves to, mounts Handler,
// and builds link URLs with TokenURL.
package download

import (
	"context"
	"io/fs"
	"net/url"
)

// MountPath is where Handler has to be mounted for the URLs TokenURL
// builds to resolve. The token occupies the segment after it.
const MountPath = "/file-downloads"

// tokenPathValue names the ServeMux wildcard carrying the token.
const tokenPathValue = "token"

// GrantStore resolves a download token to the file it grants access to.
//
// Redeem returns false for a token that is unknown, expired, or no
// longer resolvable — the caller can't tell those apart, and neither can
// Handler, which renders all of them as "not found". Implementations
// enforce expiry themselves; Handler serves whatever it is handed.
//
// Redemption is not single-use: a download process may retry a dropped
// transfer or issue several ranged requests against one URL. Expiry, not
// a use count, is what bounds a link.
//
// The returned file belongs to the caller, which closes it.
type GrantStore interface {
	Redeem(ctx context.Context, token string) (fs.File, bool)
}

// TokenURL builds the absolute URL that redeems token against a Handler
// mounted at MountPath under baseURL.
func TokenURL(baseURL *url.URL, token string) string {
	return baseURL.JoinPath(MountPath, token).String()
}
