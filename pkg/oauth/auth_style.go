package oauth

import "golang.org/x/oauth2"

// TokenEndpointAuthStyle translates an authorization server's advertised token
// endpoint authentication method into how the credentials should be sent.
//
// Auto-detection works by trying one form and retrying on rejection, which costs
// an extra round trip and does not always recover, so an advertised method is
// used when there is one.
func TokenEndpointAuthStyle(method string) oauth2.AuthStyle {
	switch method {
	case "client_secret_post":
		return oauth2.AuthStyleInParams
	case "client_secret_basic":
		return oauth2.AuthStyleInHeader
	case "none":
		// A public client sends no secret, in the body form.
		return oauth2.AuthStyleInParams
	default:
		return oauth2.AuthStyleAutoDetect
	}
}

// PreferredTokenEndpointAuthMethod picks from what a server advertises, in the
// order OAuth 2.1 prefers.
func PreferredTokenEndpointAuthMethod(supported []string) string {
	for _, preferred := range []string{"client_secret_post", "client_secret_basic"} {
		for _, method := range supported {
			if method == preferred {
				return preferred
			}
		}
	}
	return ""
}
