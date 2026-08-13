package authz

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/pwhash"
)

type APIKeyExecutor func(context.Context, func(ctx context.Context, hash []byte, scopes []Scope))

type APIKeyResolver interface {
	GetAPIKeyExecutorByKid(ctx context.Context, kid string) (APIKeyExecutor, error)
}

func APIKeysMiddleware(
	resolver APIKeyResolver,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok {
			next.ServeHTTP(w, r)
			return
		}

		exec, err := resolver.GetAPIKeyExecutorByKid(r.Context(), user)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				log.Info(r.Context(), "API key not found", "kid", user)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			log.Error(r.Context(), "Failed to get API key", "error", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		exec(r.Context(), func(ctx context.Context, hash []byte, scopes []Scope) {
			if _, err := pwhash.VerifyHash([]byte(pass), hash, pwhash.CredentialTypeAPIKey); err != nil {
				log.Info(ctx, "API key authentication failed", "kid", user)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			ctx = WithAllowedScopes(ctx, scopes...)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
}
