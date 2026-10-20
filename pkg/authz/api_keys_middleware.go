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

type APIKeyExecutor func(context.Context, func(ctx context.Context, hash []byte, scopes []Scope))

type APIKeyResolver interface {
	GetAPIKeyExecutorByKid(ctx context.Context, kid string) (APIKeyExecutor, error)
}

// APIKeysMiddleware authenticates a request that carries an API key as a
// bearer token. The Authorization header of a key it accepts is removed from the
// request, so a later middleware does not reject it as a token it does not
// know. Basic auth
// with the key ID and secret is still accepted but deprecated, and each use is
// logged.
func APIKeysMiddleware(
	resolver APIKeyResolver,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kid, secret, basic, ok := apiKeyCredentials(r)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		if basic {
			log.Warn(r.Context(), "API key sent as deprecated basic auth",
				"kid", kid,
				"remote_addr", r.RemoteAddr,
				"forwarded_for", r.Header.Get("X-Forwarded-For"),
				"user_agent", r.UserAgent())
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
			authenticated.Header = r.Header.Clone()
			authenticated.Header.Del("Authorization")
			next.ServeHTTP(w, authenticated)
		})
	})
}

// apiKeyCredentials returns the key ID and secret of a request's API key, and
// whether it came as deprecated basic auth. A bearer token that is not an API
// key is left for other middleware.
func apiKeyCredentials(r *http.Request) (kid, secret string, basic, ok bool) {
	if kid, secret, ok := r.BasicAuth(); ok {
		return kid, secret, true, true
	}
	token, isBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !isBearer {
		return "", "", false, false
	}
	kid, secret, ok = parseAPIKeyToken(token)
	return kid, secret, false, ok
}
