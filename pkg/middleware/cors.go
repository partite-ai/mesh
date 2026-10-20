package middleware

import (
	"net"
	"net/http"
	"strings"

	"github.com/rs/cors"
)

// LoopbackOrigins are the origins of pages served from this machine, on any
// port.
var LoopbackOrigins = []string{
	"http://localhost", "http://localhost:*",
	"https://localhost", "https://localhost:*",
	"http://127.0.0.1", "http://127.0.0.1:*",
	"https://127.0.0.1", "https://127.0.0.1:*",
	"http://[::1]", "http://[::1]:*",
	"https://[::1]", "https://[::1]:*",
}

// CORS lets pages on allowedOrigins call the APIs from the browser. An origin
// may hold one "*" standing for any text, and "*" alone allows every origin.
// Callers sign in with a header they set themselves, never a cookie, so
// requests do not carry browser credentials.
func CORS(allowedOrigins []string) func(http.Handler) http.Handler {
	return newCORS(allowedOrigins).Handler
}

// RefuseOtherSites refuses requests that a page on another site could have
// made: one whose Origin is not in allowedOrigins, or one whose Host is not
// loopback, an IP address or in allowedHosts, as a DNS rebinding attack
// sends. A server that takes callers without credentials needs it, since CORS
// only stops a page reading a response, not sending the request.
func RefuseOtherSites(allowedOrigins, allowedHosts []string) func(http.Handler) http.Handler {
	c := newCORS(allowedOrigins)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !hostAllowed(r.Host, allowedHosts) {
				http.Error(w, "host not allowed", http.StatusForbidden)
				return
			}
			if r.Header.Get("Origin") != "" && !c.OriginAllowed(r) {
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func newCORS(allowedOrigins []string) *cors.Cors {
	return cors.New(cors.Options{
		AllowedOrigins: allowedOrigins,
		AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete},
		AllowedHeaders: []string{"*"},
		ExposedHeaders: []string{"Location", "WWW-Authenticate", "Retry-After", "Content-Disposition"},
	})
}

func hostAllowed(hostport string, allowedHosts []string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || net.ParseIP(host) != nil {
		return true
	}
	for _, allowed := range allowedHosts {
		if strings.EqualFold(host, allowed) {
			return true
		}
	}
	return false
}
