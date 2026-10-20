package accesspoint

import "testing"

func TestCheckRedirectURI(t *testing.T) {
	for _, tc := range []struct {
		uri string
		ok  bool
	}{
		{"https://claude.ai/api/mcp/auth_callback", true},
		{"https://app.example/callback?tenant=1", true},
		{"http://localhost:6274/oauth/callback", true},
		{"http://127.0.0.1/callback", true},
		{"http://[::1]:8080/callback", true},
		{"http://app.example/callback", false},
		{"https://app.example/callback#frag", false},
		{"https://user:pw@app.example/callback", false},
		{"/callback", false},
		{"com.example.app:/callback", false},
		{"ftp://app.example/callback", false},
	} {
		if err := CheckRedirectURI(tc.uri); (err == nil) != tc.ok {
			t.Errorf("CheckRedirectURI(%q) = %v, want ok %v", tc.uri, err, tc.ok)
		}
	}
}

func TestRedirectURIAllowed(t *testing.T) {
	registered := []string{"https://app.example/callback", "http://localhost/oauth/callback", "http://127.0.0.1:9000/cb?x=1"}
	for _, tc := range []struct {
		uri string
		ok  bool
	}{
		{"https://app.example/callback", true},
		{"https://app.example/callback/", false},
		{"https://app.example:8443/callback", false},
		{"https://app.example/callback?extra=1", false},
		{"http://localhost/oauth/callback", true},
		{"http://localhost:6274/oauth/callback", true},
		{"http://localhost:6274/other", false},
		{"http://127.0.0.1:6274/oauth/callback", false},
		{"http://127.0.0.1:1234/cb?x=1", true},
		{"http://127.0.0.1:1234/cb", false},
		{"https://localhost:6274/oauth/callback", false},
	} {
		if got := redirectURIAllowed(registered, tc.uri); got != tc.ok {
			t.Errorf("redirectURIAllowed(%q) = %v, want %v", tc.uri, got, tc.ok)
		}
	}
}
