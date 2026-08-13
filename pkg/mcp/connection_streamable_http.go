package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/sse"
)

type streamableHTTPConnection struct {
	id              string
	url             *url.URL
	httpClient      *http.Client
	authFlow        AuthFlow
	clientInfoStore OAuthClientInfoStore
	tokenStore      OAuthTokenStore
}

func NewStreamableHTTPConnection(
	id string,
	url *url.URL,
	flow AuthFlow,
	clientInfoStore OAuthClientInfoStore,
	tokenStore OAuthTokenStore,
	roundTripper http.RoundTripper,
	username string,
	password string,
	headerName string,
	headerValue string,
) *streamableHTTPConnection {

	var client *http.Client
	switch flow {
	case AuthFlowOAuthAuthorizationCode:
		client = NewOAuthAuthorizationCodeClient(clientInfoStore, tokenStore, roundTripper)
	case AuthFlowOAuthClientCredentials:
		client = NewOAuthClientCredentialsClient(clientInfoStore.GetOAuthClientInfo, roundTripper)
	case AuthFlowBasic:
		client = NewBasicAuthenticationClient(username, password, roundTripper)
	case AuthFlowHeader:
		client = NewHeaderAuthenticationClient(headerName, headerValue, roundTripper)
	default:
		client = &http.Client{
			Transport: roundTripper,
		}
	}
	conn := &streamableHTTPConnection{
		id:              id,
		url:             url,
		httpClient:      client,
		authFlow:        flow,
		clientInfoStore: clientInfoStore,
		tokenStore:      tokenStore,
	}
	return conn
}

var _ OAuthConnection = (*streamableHTTPConnection)(nil)

func (c *streamableHTTPConnection) ID() string {
	return c.id
}

func (c *streamableHTTPConnection) TestCredentials(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url.String(), nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("unauthorized: %s", resp.Status)
	}

	return nil
}

func (c *streamableHTTPConnection) AuthFlow() AuthFlow {
	return c.authFlow
}

func (c *streamableHTTPConnection) OAuthConnectionInfo() *OAuthConnectionInfo {
	return &OAuthConnectionInfo{
		BaseURL:         authBaseURL(c.url),
		ClientInfoStore: c.clientInfoStore,
		TokenStore:      c.tokenStore,
	}
}

func (c *streamableHTTPConnection) ResumeSession(ctx context.Context, state *SessionState, cacheHooks SessionCacheHooks) StatefulSession {
	return &streamableHTTPSession{
		baseSession: baseSession{
			cacheHooks:   cacheHooks,
			sessionState: *state,
		},
		url:    c.url,
		client: c.httpClient,
	}
}

func (c *streamableHTTPConnection) createSession(ctx context.Context) (ConnectionSession, error) {
	session := &streamableHTTPSession{
		url:    c.url,
		client: c.httpClient,
	}

	return session, nil
}

type streamableHTTPSession struct {
	baseSession
	url    *url.URL
	client *http.Client
}

var _ ConnectionSession = (*streamableHTTPSession)(nil)
var _ StatefulSession = (*streamableHTTPSession)(nil)

func (s *streamableHTTPSession) start(ctx context.Context) error {
	return nil
}

func (s *streamableHTTPSession) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return s.baseSession.getTools(ctx, s.sendRequest)
}

func (s *streamableHTTPSession) sendRequest(
	ctx context.Context,
	mcpRequest *jsonRPCRequest,
) (*JSONRPCResponse, error) {
	requestContent, err := json.Marshal(mcpRequest)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// Create HTTP request
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url.String(), bytes.NewReader(requestContent))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Set headers
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "application/json, text/event-stream")

	if s.sessionState.SessionID != "" {
		httpRequest.Header.Set("Mcp-Session-Id", s.sessionState.SessionID)
	}

	resp, err := s.client.Do(httpRequest)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Error(ctx, "failed to send request", "status", resp.Status)
		return nil, &responseStatusError{code: resp.StatusCode}
	}

	if sessionID := resp.Header.Get("Mcp-Session-Id"); mcpRequest.Method == "initialize" && s.sessionState.SessionID == "" {
		s.setSessionID(ctx, sessionID)
	}

	contentType := resp.Header.Get("Content-Type")
	switch contentType {
	case "application/json":
		var response JSONRPCResponse
		if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
			return nil, fmt.Errorf("failed to decode JSON response: %w", err)
		}
		return &response, nil
	case "text/event-stream":
		return s.handleEventStream(resp.Body)
	default:
		return nil, fmt.Errorf("unsupported content type: %s", contentType)
	}
}

func (s *streamableHTTPSession) handleEventStream(body io.Reader) (*JSONRPCResponse, error) {
	for event, err := range sse.ReadEventStream(body) {
		if err != nil {
			return nil, fmt.Errorf("failed to read SSE stream: %w", err)
		}

		// TODO: support resuming session on error

		var message struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
			Result  json.RawMessage `json:"result"`
			Error   json.RawMessage `json:"error"`
		}

		if err := json.Unmarshal([]byte(event.Data), &message); err != nil {
			return nil, fmt.Errorf("failed to unmarshal SSE event: %w", err)
		}
		if message.JSONRPC != "2.0" {
			return nil, fmt.Errorf("invalid JSON-RPC version: %s", message.JSONRPC)
		}
		if message.Result != nil {
			return &JSONRPCResponse{
				JSONRPC: message.JSONRPC,
				ID:      string(message.ID),
				Result:  message.Result,
			}, nil
		}

		if message.Error != nil {
			var errResponse jsonRPCError
			if err := json.Unmarshal(message.Error, &errResponse); err != nil {
				return nil, fmt.Errorf("failed to unmarshal error response: %w", err)
			}
			return &JSONRPCResponse{
				JSONRPC: message.JSONRPC,
				ID:      string(message.ID),
				Error:   &errResponse,
			}, nil
		}

		if message.Method != "" {
			if message.ID != nil {
				// FUTURE: handle inbound requests
			} else {
				// Notification
				switch message.Method {
				case "notifications/tools/list_changed":
					s.resetTools()
				}
			}
		}
	}

	return nil, fmt.Errorf("no response received")
}

func (s *streamableHTTPSession) sendNotification(
	ctx context.Context,
	notif *jsonRPCNotification,
) error {
	requestContent, err := json.Marshal(notif)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	// Create HTTP request
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url.String(), bytes.NewReader(requestContent))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	// Set headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	if s.sessionState.SessionID != "" {
		req.Header.Set("Mcp-Session-Id", s.sessionState.SessionID)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted {
		buf := make([]byte, 1024)
		n, _ := io.ReadFull(resp.Body, buf)
		log.Error(ctx, "failed to send request", "status", resp.Status, "body", string(buf[:n]))
		return fmt.Errorf("failed to send request: %s", resp.Status)
	}

	return nil
}

func (s *streamableHTTPSession) destroy(ctx context.Context) error {
	s.baseSession.onDestroy(ctx)
	if s.sessionState.SessionID != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.url.String(), nil)
		if err != nil {
			return fmt.Errorf("failed to create delete request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Mcp-Session-Id", s.sessionState.SessionID)
		resp, err := s.client.Do(req)
		if err != nil {
			return fmt.Errorf("failed to send delete request: %w", err)
		}
		defer resp.Body.Close()
	}
	return nil
}

func (s *streamableHTTPSession) isValid() bool {
	return true
}

func (s *streamableHTTPSession) Terminate(ctx context.Context) error {
	return s.destroy(ctx)
}

type responseStatusError struct {
	code int
}

func (e *responseStatusError) Error() string {
	return fmt.Sprintf("response status error: %d", e.code)
}

func (e *responseStatusError) StatusCode() int {
	return e.code
}
