package authz

import (
	"net/http"
)

// RequireAnyScopeMiddleware refuses a request whose caller has none of scopes,
// before anything reads its body: 401 to a caller that didn't authenticate,
// and 403 to one that did.
func RequireAnyScopeMiddleware(checker ScopeChecker, scopes []Scope, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, scope := range scopes {
			if checker.CheckScope(r.Context(), scope, "") {
				next.ServeHTTP(w, r)
				return
			}
		}
		if _, authenticated := AllowedScopesFromContext(r.Context()); !authenticated {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		http.Error(w, "Forbidden", http.StatusForbidden)
	})
}
