package authz

import (
	"net/http"
)

// RequireScopeMiddleware lets a request through to next only when checker
// allows scope. A request whose caller didn't authenticate gets 401, and one
// whose caller lacks the scope gets 403.
func RequireScopeMiddleware(
	scope Scope,
	checker ScopeChecker,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !checker.CheckScope(r.Context(), scope, "") {
			if _, authenticated := AllowedScopesFromContext(r.Context()); !authenticated {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
