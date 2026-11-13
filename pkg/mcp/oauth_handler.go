package mcp

import (
	"context"
	"net/http"
	"sync"
	"time"

	"golang.org/x/oauth2"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
)

// tokenTimeout bounds getting or renewing a token for the transport. The
// transport asks with its own context, which is never cancelled, so without it
// a renewal waiting on the database or the authorization server would wait
// forever, and hold the transport's lock while it does.
const tokenTimeout = 30 * time.Second

// storedTokenHandler supplies access tokens to the MCP transport. Authorization
// happens out of band, through the connection configuration API, so this
// handler never drives an interactive flow: it hands out what OAuthTokens has
// and reports when a reconnect is needed.
//
// The transport asks for a token before every outgoing request, and calls
// Authorize after a request the server refused.
type storedTokenHandler struct {
	tokens OAuthTokens

	mu sync.Mutex
	// sent is the access token last handed to the transport, so a refusal can
	// say which token was refused.
	sent string
}

var _ sdkauth.OAuthHandler = (*storedTokenHandler)(nil)

func newStoredTokenHandler(tokens OAuthTokens) *storedTokenHandler {
	return &storedTokenHandler{tokens: tokens}
}

func (h *storedTokenHandler) TokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	ctx, cancel := context.WithTimeout(ctx, tokenTimeout)
	defer cancel()
	token, err := h.tokens.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.sent = token.AccessToken
	h.mu.Unlock()
	return oauth2.StaticTokenSource(token), nil
}

// Authorize runs when the server rejects a request. There is no interactive flow
// available here, so it makes one attempt at a fresh token; a second failure means
// the stored grant is no longer usable.
func (h *storedTokenHandler) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	// A 403 refuses the request, not the token: a new token for the same
	// grant has the same permissions, so the stored one is kept.
	if resp != nil && resp.StatusCode == http.StatusForbidden {
		return notAuthorizedError("The MCP server refused the request: the stored credentials do not permit it. Reconnect this connection with the access it needs.")
	}
	ctx, cancel := context.WithTimeout(ctx, tokenTimeout)
	defer cancel()

	h.mu.Lock()
	sent := h.sent
	h.mu.Unlock()
	if sent == "" {
		return notAuthorizedError("The MCP server rejected the stored credentials. Reconnect this connection to authorize it again.")
	}

	if err := h.tokens.Rejected(ctx, sent); err != nil {
		return err
	}
	if _, err := h.tokens.AccessToken(ctx); err != nil {
		log.Debug(ctx, "failed to renew MCP OAuth token", "error", err)
		return notAuthorizedError("The MCP server rejected the stored credentials and they could not be refreshed. Reconnect this connection to authorize it again.")
	}
	return nil
}

// authorizationError is a call that could not be authorized. The SDK reports
// it wrapped in a JSON-RPC error of its own, though the call never reached
// the server.
type authorizationError struct {
	error
}

func (e *authorizationError) Unwrap() error { return e.error }

func notAuthorizedError(message string) error {
	return &authorizationError{errors.Enhanced(errors.New(message)).WithUserMessage(message)}
}
