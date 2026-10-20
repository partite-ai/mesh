package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRefuseOtherSites(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	allowedOrigins := append(LoopbackOrigins, "https://app.example.com")
	handler := RefuseOtherSites(allowedOrigins, []string{"mesh"})(next)

	cases := []struct {
		name   string
		host   string
		origin string
		want   int
	}{
		{"no origin", "localhost:8080", "", http.StatusOK},
		{"loopback origin", "localhost:8080", "http://localhost:3000", http.StatusOK},
		{"loopback origin without a port", "localhost:8080", "http://localhost", http.StatusOK},
		{"IPv6 loopback origin", "[::1]:8080", "http://[::1]:3000", http.StatusOK},
		{"listed origin", "localhost:8080", "https://app.example.com", http.StatusOK},
		{"other origin", "localhost:8080", "https://evil.example", http.StatusForbidden},
		{"origin that starts like loopback", "localhost:8080", "http://localhost.evil.example", http.StatusForbidden},
		{"null origin", "localhost:8080", "null", http.StatusForbidden},
		{"IP address host", "192.168.1.5:8080", "", http.StatusOK},
		{"listed host", "mesh:8080", "", http.StatusOK},
		{"rebound host", "evil.example:8080", "", http.StatusForbidden},
		{"rebound host with its own origin", "evil.example:8080", "http://evil.example:8080", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/conversations", nil)
			r.Host = tc.host
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}

// A preflight for PUT is answered, and a response's Location can be read by
// the page.
func TestCORSHeaders(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	handler := CORS([]string{"*"})(next)

	r := httptest.NewRequest(http.MethodOptions, "/notification-channels/x", nil)
	r.Header.Set("Origin", "https://app.example.com")
	r.Header.Set("Access-Control-Request-Method", http.MethodPut)
	r.Header.Set("Access-Control-Request-Headers", "authorization")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if got := w.Header().Get("Access-Control-Allow-Methods"); got != http.MethodPut {
		t.Errorf("Access-Control-Allow-Methods %q, want PUT", got)
	}
	if got := w.Header().Get("Access-Control-Allow-Credentials"); got != "" {
		t.Errorf("Access-Control-Allow-Credentials %q, want none", got)
	}

	r = httptest.NewRequest(http.MethodPost, "/conversations", nil)
	r.Header.Set("Origin", "https://app.example.com")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if got := w.Header().Get("Access-Control-Expose-Headers"); got == "" {
		t.Error("no Access-Control-Expose-Headers")
	}
}
