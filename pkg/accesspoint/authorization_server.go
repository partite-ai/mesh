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
// its endpoints. A client gets a token with the client credentials grant, or
// with the authorization code grant for an MCP client that only knows that
// one. Its authorization endpoint signs no one in: it sends the client back
// with a code at once, and the client still needs its secret to trade the
// code for a token.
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
	mux.HandleFunc("GET /access-points/{access_point_id}/oauth/authorize", s.serveAuthorize)
	mux.HandleFunc("POST /access-points/{access_point_id}/oauth/token", s.serveToken)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server/access-points/{access_point_id}", s.serveMetadata)
}

func (s *AuthorizationServer) serveToken(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTokenRequestBytes)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "the request body is not a form")
		return
	}
	grantType := r.PostForm.Get("grant_type")
	if grantType != "client_credentials" && grantType != "authorization_code" {
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "only client_credentials and authorization_code are supported")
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
		now := time.Now()
		if grantType == "authorization_code" {
			code, err := readAuthorizationCode(keys.Checking(now), r.PostForm.Get("code"), now)
			if err != nil || code.ClientID != client.ClientID || code.RedirectURI != r.PostForm.Get("redirect_uri") ||
				!codeVerifierMatches(r.PostForm.Get("code_verifier"), code.CodeChallenge) {
				writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "")
				return
			}
		}
		key, ok := keys.Current()
		if !ok {
			log.Error(ctx, "access point has no signing key", "access_point_id", client.AccessPointID)
			writeOAuthError(w, http.StatusInternalServerError, "server_error", "")
			return
		}
		token, err := issueClientToken(key, AccessPointURL(publicBase(s.baseURL, r), client.AccessPointID), client, now)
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

// serveAuthorize sends a client back to its redirect URI with a code, with no
// sign-in: whoever trades the code for a token signs in then, with the
// client's secret. A request with an unknown client or a redirect URI the
// client didn't register is refused here, never redirected, so the endpoint
// can't send a browser anywhere else (RFC 6749 4.1.2.1).
func (s *AuthorizationServer) serveAuthorize(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	clientID, redirectURI := query.Get("client_id"), query.Get("redirect_uri")
	if clientID == "" || redirectURI == "" {
		http.Error(w, "client_id and redirect_uri are required", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	accessPointID := r.PathValue("access_point_id")
	exec, err := s.resolver.ResolveClientForAuthorization(ctx, accessPointID, clientID)
	if errors.Is(err, ErrInvalidClient) {
		log.Info(ctx, "authorization for an unknown access point client", "access_point_id", accessPointID, "client_id", clientID)
		http.Error(w, "unknown client", http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Error(ctx, "failed to resolve access point client", "access_point_id", accessPointID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	exec(ctx, func(ctx context.Context, client *Client) {
		if !redirectURIAllowed(client.RedirectURIs, redirectURI) {
			http.Error(w, "redirect_uri is not registered for the client", http.StatusBadRequest)
			return
		}
		issuer := AccessPointURL(publicBase(s.baseURL, r), client.AccessPointID)
		redirect := func(params url.Values) {
			params.Set("iss", issuer)
			if state := query.Get("state"); state != "" {
				params.Set("state", state)
			}
			target, _ := url.Parse(redirectURI)
			values := target.Query()
			for name, value := range params {
				values[name] = value
			}
			target.RawQuery = values.Encode()
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, target.String(), http.StatusFound)
		}
		redirectError := func(code, description string) {
			redirect(url.Values{"error": {code}, "error_description": {description}})
		}

		if query.Get("response_type") != "code" {
			redirectError("unsupported_response_type", "only response_type code is supported")
			return
		}
		// An S256 challenge is the 43 characters of an unpadded base64url
		// SHA-256 hash.
		challenge := query.Get("code_challenge")
		if query.Get("code_challenge_method") != "S256" || len(challenge) != 43 {
			redirectError("invalid_request", "PKCE with code_challenge_method S256 is required")
			return
		}

		keys, err := s.credentials.SigningKeys(ctx, SigningKeysKey(client.AccessPointID))
		if err != nil {
			log.Error(ctx, "failed to load access point signing keys", "access_point_id", client.AccessPointID, "error", err)
			redirectError("server_error", "")
			return
		}
		key, ok := keys.Current()
		if !ok {
			log.Error(ctx, "access point has no signing key", "access_point_id", client.AccessPointID)
			redirectError("server_error", "")
			return
		}
		code, err := issueAuthorizationCode(key, authorizationCode{
			ClientID:      client.ClientID,
			RedirectURI:   redirectURI,
			CodeChallenge: challenge,
			ExpiresAt:     time.Now().Add(authorizationCodeLifetime).Unix(),
		})
		if err != nil {
			log.Error(ctx, "failed to sign authorization code", "access_point_id", client.AccessPointID, "error", err)
			redirectError("server_error", "")
			return
		}
		redirect(url.Values{"code": {code}})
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
			"issuer":                                         issuer,
			"authorization_endpoint":                         issuer + "/oauth/authorize",
			"token_endpoint":                                 issuer + "/oauth/token",
			"grant_types_supported":                          []string{"client_credentials", "authorization_code"},
			"token_endpoint_auth_methods_supported":          []string{"client_secret_basic", "client_secret_post"},
			"response_types_supported":                       []string{"code"},
			"code_challenge_methods_supported":               []string{"S256"},
			"authorization_response_iss_parameter_supported": true,
		})
	})
}
