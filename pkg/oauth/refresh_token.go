package oauth

import (
	"net/url"
	"strings"

	"golang.org/x/oauth2"
)

// refreshTokenParams are the parameters some authorization servers, named by
// the host of their authorization endpoint, need in an authorization request
// before they issue a refresh token. Without one, a credential works only until
// its first access token expires. Most servers issue one without being asked,
// or for the standard offline_access scope.
var refreshTokenParams = map[string]map[string]string{
	// Google issues a refresh token only for offline access, and only the
	// first time a user consents to a client unless asked for consent again.
	"accounts.google.com": {"access_type": "offline", "prompt": "consent"},
	"www.dropbox.com":     {"token_access_type": "offline"},
}

// RefreshTokenOptions returns the parameters an authorization request to
// authorizationURL needs before its server issues a refresh token. A parameter
// the URL already has is left as it is, since some servers refuse a request
// that repeats one.
func RefreshTokenOptions(authorizationURL string) []oauth2.AuthCodeOption {
	u, err := url.Parse(authorizationURL)
	if err != nil {
		return nil
	}
	query := u.Query()
	var options []oauth2.AuthCodeOption
	for name, value := range refreshTokenParams[strings.ToLower(u.Hostname())] {
		if !query.Has(name) {
			options = append(options, oauth2.SetAuthURLParam(name, value))
		}
	}
	return options
}
