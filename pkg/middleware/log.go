package middleware

import (
	"net/http"

	"github.com/partite-ai/mesh/pkg/log"
)

func Logger(logger *log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r = r.WithContext(log.WithLogger(r.Context(), logger))
			// TODO: Add request logging here
			next.ServeHTTP(w, r)
		})
	}
}
