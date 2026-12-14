package oauth_test

import (
	"net/url"
	"testing"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/oauth"
)

// TestAuthorizationRequestsAskForARefreshToken builds authorization requests
// to servers that issue a refresh token only when asked in their own way, and
// to one that needs nothing.
func TestAuthorizationRequestsAskForARefreshToken(t *testing.T) {
	for _, tc := range []struct {
		authorizationURL string
		want             map[string]string
	}{
		{"https://accounts.google.com/o/oauth2/v2/auth", map[string]string{"access_type": "offline", "prompt": "consent"}},
		{"https://www.dropbox.com/oauth2/authorize", map[string]string{"token_access_type": "offline"}},
		{"https://auth.example.com/authorize", map[string]string{"access_type": "", "prompt": "", "token_access_type": ""}},
	} {
		t.Run(tc.authorizationURL, func(t *testing.T) {
			config := &oauth2.Config{ClientID: "client", Endpoint: oauth2.Endpoint{AuthURL: tc.authorizationURL}}
			got, err := url.Parse(config.AuthCodeURL("state", oauth.RefreshTokenOptions(tc.authorizationURL)...))
			if err != nil {
				t.Fatal(err)
			}
			for name, want := range tc.want {
				if value := got.Query().Get(name); value != want {
					t.Errorf("%s = %q, want %q", name, value, want)
				}
			}
		})
	}
}

// An authorization URL that already sets a parameter keeps its own value, and
// the parameter is not sent twice.
func TestAnAuthorizationURLKeepsTheParametersItHas(t *testing.T) {
	const authorizationURL = "https://accounts.google.com/o/oauth2/v2/auth?access_type=online"
	config := &oauth2.Config{ClientID: "client", Endpoint: oauth2.Endpoint{AuthURL: authorizationURL}}
	got, err := url.Parse(config.AuthCodeURL("state", oauth.RefreshTokenOptions(authorizationURL)...))
	if err != nil {
		t.Fatal(err)
	}
	if values := got.Query()["access_type"]; len(values) != 1 || values[0] != "online" {
		t.Errorf("access_type = %q, want just the URL's own", values)
	}
	if value := got.Query().Get("prompt"); value != "consent" {
		t.Errorf("prompt = %q, want consent", value)
	}
}
