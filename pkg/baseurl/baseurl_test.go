package baseurl

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// A configured base is the base of every request. Without one, the base is
// the request's host, over https when the request came over TLS or a proxy
// says it did.
func TestTheBaseURLIsTheConfiguredOneOrTheRequests(t *testing.T) {
	configured, _ := url.Parse("https://public.example/mesh/")
	cases := []struct {
		name      string
		public    *url.URL
		tls       bool
		forwarded string
		want      string
	}{
		{"configured", configured, false, "http", "https://public.example/mesh/"},
		{"plain", nil, false, "", "http://mesh.internal/"},
		{"over TLS", nil, true, "", "https://mesh.internal/"},
		{"behind a TLS proxy", nil, false, "https", "https://mesh.internal/"},
		{"behind a plain proxy", nil, false, "http", "http://mesh.internal/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "http://mesh.internal/webhooks/x", nil)
			if tc.tls {
				r.TLS = &tls.ConnectionState{}
			}
			if tc.forwarded != "" {
				r.Header.Set("X-Forwarded-Proto", tc.forwarded)
			}
			var got *url.URL
			BaseURLMiddleware(tc.public, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = BaseURL(r.Context())
			})).ServeHTTP(httptest.NewRecorder(), r)
			if got == nil || got.String() != tc.want {
				t.Errorf("base = %v, want %s", got, tc.want)
			}
		})
	}
}
