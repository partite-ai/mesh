package authz

import (
	"net/http"
)

func RequireScopeMiddleware(
	scope Scope,
	checker ScopeChecker,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !checker.CheckScope(r.Context(), scope, "") {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
