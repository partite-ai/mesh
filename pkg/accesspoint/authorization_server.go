package accesspoint

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/log"
)

// maxTokenRequestBytes bounds the body of a token request.
const maxTokenRequestBytes = 64 << 10

// AuthorizationServer issues tokens to an access point's clients, which sign
// in with a client ID and a secret, and serves the metadata that describes
// its token endpoint.
type AuthorizationServer struct {
	resolver    Resolver
	credentials credential.Service

	// baseURL is the scheme and host access point URLs start with. When it is
	// nil they are taken from the request.
	baseURL *url.URL
}

func NewAuthorizationServer(resolver Resolver, credentials credential.Service, baseURL *url.URL) *AuthorizationServer {
	return &AuthorizationServer{resolver: resolver, credentials: credentials, baseURL: baseURL}
}

// Register adds the authorization server's routes to mux.
func (s *AuthorizationServer) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /access-points/{access_point_id}/oauth/token", s.serveToken)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server/access-points/{access_point_id}", s.serveMetadata)
}

func (s *AuthorizationServer) serveToken(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTokenRequestBytes)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "the request body is not a form")
		return
	}
	if r.PostForm.Get("grant_type") != "client_credentials" {
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "only client_credentials is supported")
		return
	}
	clientID, secret, basic, ok := tokenRequestCredentials(r)
	if !ok {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "send the client ID and secret once, as basic auth or in the form")
		return
	}

	ctx := r.Context()
	accessPointID := r.PathValue("access_point_id")
	exec, err := s.resolver.ResolveClient(ctx, accessPointID, clientID, secret)
	if errors.Is(err, ErrInvalidClient) {
		log.Info(ctx, "access point client refused", "access_point_id", accessPointID, "client_id", clientID)
		if basic {
			w.Header().Set("WWW-Authenticate", `Basic realm="access point"`)
		}
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "")
		return
	}
	if err != nil {
		log.Error(ctx, "failed to resolve access point client", "access_point_id", accessPointID, "error", err)
		writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
		return
	}

	exec(ctx, func(ctx context.Context, client *Client) {
		keys, err := s.credentials.SigningKeys(ctx, SigningKeysKey(client.AccessPointID))
		if err != nil {
			log.Error(ctx, "failed to load access point signing keys", "access_point_id", client.AccessPointID, "error", err)
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
			return
		}
		key, ok := keys.Current()
		if !ok {
			log.Error(ctx, "access point has no signing key", "access_point_id", client.AccessPointID)
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
			return
		}
		token, err := issueClientToken(key, AccessPointURL(publicBase(s.baseURL, r), client.AccessPointID), client, time.Now())
		if err != nil {
			log.Error(ctx, "failed to sign access point token", "access_point_id", client.AccessPointID, "error", err)
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(ctx, w, http.StatusOK, map[string]any{
			"access_token": token,
			"token_type":   "Bearer",
			"expires_in":   int(client.TokenLifetime.Seconds()),
		})
	})
}

// tokenRequestCredentials returns the client ID and secret of a token request,
// sent as basic auth or in the form but not both.
func tokenRequestCredentials(r *http.Request) (clientID, secret string, basic, ok bool) {
	formID, formSecret := r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	if username, password, isBasic := r.BasicAuth(); isBasic {
		if formSecret != "" {
			return "", "", false, false
		}
		// Basic auth carries the ID and secret form-encoded (RFC 6749 2.3.1).
		clientID, err := url.QueryUnescape(username)
		if err != nil {
			return "", "", false, false
		}
		secret, err := url.QueryUnescape(password)
		if err != nil {
			return "", "", false, false
		}
		return clientID, secret, true, clientID != ""
	}
	return formID, formSecret, false, formID != "" && formSecret != ""
}

func (s *AuthorizationServer) serveMetadata(w http.ResponseWriter, r *http.Request) {
	withAccessPoint(s.resolver, w, r, func(ctx context.Context, accessPoint *AccessPoint) {
		if !accessPoint.IssuesTokens {
			http.NotFound(w, r)
			return
		}
		issuer := AccessPointURL(publicBase(s.baseURL, r), accessPoint.ID)
		writeJSON(ctx, w, http.StatusOK, map[string]any{
			"issuer":                                issuer,
			"token_endpoint":                        issuer + "/oauth/token",
			"grant_types_supported":                 []string{"client_credentials"},
			"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
			"response_types_supported":              []string{},
		})
	})
}
