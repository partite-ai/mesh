package authz

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/pwhash"
)

// apiKeyBearerPrefix starts a bearer token that is an API key:
// pak_<key ID>_<secret>. Neither a key ID nor a secret holds an underscore.
const apiKeyBearerPrefix = "pak_"

type APIKeyExecutor func(context.Context, func(ctx context.Context, hash []byte, scopes []Scope))

type APIKeyResolver interface {
	GetAPIKeyExecutorByKid(ctx context.Context, kid string) (APIKeyExecutor, error)
}

// APIKeysMiddleware authenticates a request that carries an API key, as basic
// auth with the key ID and secret, or as a bearer token. A bearer token it
// accepts is removed from the request, so a later middleware does not reject
// it as a token it does not know.
func APIKeysMiddleware(
	resolver APIKeyResolver,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kid, secret, bearer, ok := apiKeyCredentials(r)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}

		exec, err := resolver.GetAPIKeyExecutorByKid(r.Context(), kid)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				log.Info(r.Context(), "API key not found", "kid", kid)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			log.Error(r.Context(), "Failed to get API key", "error", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		exec(r.Context(), func(ctx context.Context, hash []byte, scopes []Scope) {
			if _, err := pwhash.VerifyHash([]byte(secret), hash, pwhash.CredentialTypeAPIKey); err != nil {
				log.Info(ctx, "API key authentication failed", "kid", kid)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			ctx = WithAllowedScopes(ctx, scopes...)

			authenticated := r.WithContext(ctx)
			if bearer {
				authenticated.Header = r.Header.Clone()
				authenticated.Header.Del("Authorization")
			}
			next.ServeHTTP(w, authenticated)
		})
	})
}

// apiKeyCredentials returns the key ID and secret of a request's API key, and
// whether it came as a bearer token. A bearer token that is not an API key is
// left for other middleware.
func apiKeyCredentials(r *http.Request) (kid, secret string, bearer, ok bool) {
	if kid, secret, ok := r.BasicAuth(); ok {
		return kid, secret, false, true
	}
	token, isBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !isBearer {
		return "", "", false, false
	}
	token, isAPIKey := strings.CutPrefix(token, apiKeyBearerPrefix)
	if !isAPIKey {
		return "", "", false, false
	}
	kid, secret, _ = strings.Cut(token, "_")
	return kid, secret, true, true
}
