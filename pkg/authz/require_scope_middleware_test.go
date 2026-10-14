package authz

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A caller that didn't authenticate gets 401. A caller that did, but lacks
// the scope, gets 403, even with no scopes at all.
func TestRequireScopeMiddlewareStatus(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	handler := RequireScopeMiddleware(ScopeMeshConverse, ContextScopeChecker{}, next)

	cases := []struct {
		name   string
		scopes []Scope
		caller bool
		want   int
	}{
		{"no caller", nil, false, http.StatusUnauthorized},
		{"caller with no scopes", nil, true, http.StatusForbidden},
		{"caller without the scope", []Scope{ScopeConfigurationRead}, true, http.StatusForbidden},
		{"caller with the scope", []Scope{ScopeMeshConverse}, true, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/conversations/x", nil)
			if tc.caller {
				r = r.WithContext(WithAllowedScopes(r.Context(), tc.scopes...))
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}
