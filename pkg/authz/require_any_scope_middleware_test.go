package authz

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// bodyReadRecorder records whether anything read from it.
type bodyReadRecorder struct {
	*strings.Reader
	read bool
}

func (b *bodyReadRecorder) Read(p []byte) (int, error) {
	b.read = true
	return b.Reader.Read(p)
}

func (b *bodyReadRecorder) Close() error { return nil }

// A caller with one of the scopes is passed through. Any other is refused, and its body
// is never read: 401 when it didn't authenticate, 403 when it did.
func TestRequireAnyScopeMiddleware(t *testing.T) {
	var reached bool
	handler := RequireAnyScopeMiddleware(ContextScopeChecker{}, []Scope{ScopeConfigurationRead, ScopeConfigurationWrite},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))

	for _, tc := range []struct {
		name   string
		caller bool
		scopes []Scope
		want   int
	}{
		{"no caller", false, nil, http.StatusUnauthorized},
		{"caller with another scope", true, []Scope{ScopeMeshConverse}, http.StatusForbidden},
		{"caller that can read", true, []Scope{ScopeConfigurationRead}, http.StatusOK},
		{"caller that can only write", true, []Scope{ScopeConfigurationWrite}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reached = false
			body := &bodyReadRecorder{Reader: strings.NewReader(`{"query":"{__typename}"}`)}
			r := httptest.NewRequest(http.MethodPost, "/graphql", nil)
			r.Body = body
			if tc.caller {
				r = r.WithContext(WithAllowedScopes(r.Context(), tc.scopes...))
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want || reached != (tc.want == http.StatusOK) {
				t.Errorf("status %d, reached %v; want %d", w.Code, reached, tc.want)
			}
			if !reached && body.read {
				t.Error("the body of a refused request was read")
			}
		})
	}
}
