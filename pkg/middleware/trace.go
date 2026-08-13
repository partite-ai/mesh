package middleware

import (
	"net/http"

	"github.com/partite-ai/mesh/pkg/trace"
)

func TraceProvider(provider trace.Provider) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r = r.WithContext(trace.WithProvider(r.Context(), provider))
			next.ServeHTTP(w, r)
		})
	}
}
