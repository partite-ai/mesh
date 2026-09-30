package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/optional"
)

type McpConnectionStore struct {
	rsc               *remoteStoreClient
	requestStore      mcp.QueueRequestStore
	relaySessionStore mcp.RelaySessionStore
	httpRoundTripper  http.RoundTripper
}

var _ mcp.ConnectionStore = (*McpConnectionStore)(nil)
var _ mcp.StreamableHTTPConfigStore = (*McpConnectionStore)(nil)

func NewMcpConnectionStore(
	serverURL *url.URL,
	apiKeyID string,
	apiKeySecret string,
	requestStore mcp.QueueRequestStore,
	relaySessionStore mcp.RelaySessionStore,
	httpRoundTripper http.RoundTripper,
) *McpConnectionStore {
	return &McpConnectionStore{
		rsc: &remoteStoreClient{
			baseURL:      serverURL,
			apiKeyID:     apiKeyID,
			apiKeySecret: apiKeySecret,
		},
		requestStore:      requestStore,
		relaySessionStore: relaySessionStore,
		httpRoundTripper:  httpRoundTripper,
	}
}

func (cs *McpConnectionStore) GetConnection(ctx context.Context, id string) (mcp.Connection, error) {
	path := fmt.Sprintf("/mcpconnections/%s", url.PathEscape(id))
	var connectionInfo remotestore.McpConnection
	if err := cs.rsc.Get(ctx, requestInfo{
		Path:   path,
		Target: &connectionInfo,
	}); err != nil {
		return nil, fmt.Errorf("error fetching connection: %w", err)
	}

	switch connectionInfo.TransportType {
	case remotestore.McpConnectionTransportTypeTunnel:
		return mcp.NewTunnelConnection(id, cs.requestStore, cs.relaySessionStore, cs), nil
	case remotestore.McpConnectionTransportTypeHTTP:
		config, err := cs.streamableHTTPConfig(id, connectionInfo.TransportInfo)
		if err != nil {
			return nil, err
		}
		return mcp.NewStreamableHTTPConnection(*config), nil
	default:
		return nil, fmt.Errorf("unknown transport type: %s", connectionInfo.TransportType)
	}
}

type oauthClientInfoStore struct {
	rsc          *remoteStoreClient
	connectionID string
}

func (s *oauthClientInfoStore) GetOAuthClientInfo(ctx context.Context) (*mcp.OAuthClientInfo, error) {
	path := fmt.Sprintf("/mcpconnections/%s/oauth_clientinfo", url.PathEscape(s.connectionID))

	var info remotestore.McpOAuthClientInfo
	if err := s.rsc.Get(ctx, requestInfo{
		Path:   path,
		Target: &info,
	}); err != nil {
		return nil, fmt.Errorf("error fetching oauth client info: %w", err)
	}

	return &mcp.OAuthClientInfo{
		ClientID:     info.ClientID,
		ClientSecret: info.ClientSecret,
		TokenURL:     info.TokenURL,
		Scopes:       info.Scopes,
		Expiry:       info.Expiry,
	}, nil
}

type oauthTokenStore struct {
	rsc          *remoteStoreClient
	connectionID string
}

func (s *oauthTokenStore) StoreOAuthToken(ctx context.Context, token *oauth2.Token) error {
	path := fmt.Sprintf("/mcpconnections/%s/oauth_token", url.PathEscape(s.connectionID))
	var exp optional.Optional[time.Time]
	if !token.Expiry.IsZero() {
		exp = optional.Of(token.Expiry)
	}
	msg := remotestore.McpOAuthToken{
		AccessToken:       token.AccessToken,
		RefreshToken:      token.RefreshToken,
		AccessTokenExpiry: exp,
	}
	return s.rsc.Post(ctx, requestInfo{
		Path: path,
	}, msg)
}

func (s *oauthTokenStore) GetOAuthToken(ctx context.Context) (*oauth2.Token, error) {
	path := fmt.Sprintf("/mcpconnections/%s/oauth_token", url.PathEscape(s.connectionID))
	var token remotestore.McpOAuthToken
	if err := s.rsc.Get(ctx, requestInfo{
		Path:   path,
		Target: &token,
	}); err != nil {
		return nil, fmt.Errorf("error fetching oauth token: %w", err)
	}
	var expiry time.Time

	if token.AccessTokenExpiry.HasValue() {
		expiry = token.AccessTokenExpiry.Value()
	}

	return &oauth2.Token{
		AccessToken:  token.AccessToken,
		TokenType:    "Bearer",
		Expiry:       expiry,
		RefreshToken: token.RefreshToken,
	}, nil
}

// GetStreamableHTTPConfig returns the configuration behind a stored HTTP
// connection, so a caller can test a variation of it without rebuilding the
// credential storage it depends on.
func (cs *McpConnectionStore) GetStreamableHTTPConfig(ctx context.Context, id string) (*mcp.StreamableHTTPConfig, error) {
	path := fmt.Sprintf("/mcpconnections/%s", url.PathEscape(id))
	var connectionInfo remotestore.McpConnection
	if err := cs.rsc.Get(ctx, requestInfo{
		Path:   path,
		Target: &connectionInfo,
	}); err != nil {
		return nil, fmt.Errorf("error fetching connection: %w", err)
	}

	if connectionInfo.TransportType != remotestore.McpConnectionTransportTypeHTTP {
		return nil, fmt.Errorf("connection %s does not use an HTTP transport", id)
	}
	return cs.streamableHTTPConfig(id, connectionInfo.TransportInfo)
}

// streamableHTTPConfig assembles the connection configuration, including the
// credential stores that read this connection's secrets from the remote store.
func (cs *McpConnectionStore) streamableHTTPConfig(id string, transportInfo json.RawMessage) (*mcp.StreamableHTTPConfig, error) {
	var ts remotestore.McpConnectionTransportHTTP
	if err := json.Unmarshal(transportInfo, &ts); err != nil {
		return nil, fmt.Errorf("error unmarshalling http transport info: %w", err)
	}
	endpointURL, err := url.Parse(ts.URL)
	if err != nil {
		return nil, err
	}

	config := &mcp.StreamableHTTPConfig{
		ID:       id,
		Endpoint: endpointURL,
		// The stored configuration, so its transport may be kept open between
		// uses. A configuration assembled for one operation is not.
		Poolable: true,
		ClientInfoStore: &oauthClientInfoStore{
			rsc:          cs.rsc,
			connectionID: id,
		},
		TokenStore: &oauthTokenStore{
			rsc:          cs.rsc,
			connectionID: id,
		},
		RoundTripper: cs.httpRoundTripper,
		Headers:      httpHeaders(ts.Headers),
	}

	switch ts.AuthenticationType {
	case remotestore.McpConnectionAuthenticationTypeOAuthClientCredentials:
		config.AuthFlow = mcp.AuthFlowOAuthClientCredentials
	case remotestore.McpConnectionAuthenticationTypeOAuthAuthorizationCode:
		config.AuthFlow = mcp.AuthFlowOAuthAuthorizationCode
	case remotestore.McpConnectionAuthenticationTypeBasic:
		var basic remotestore.McpConnectionAuthenticationSettingsBasic
		if err := json.Unmarshal(ts.AuthenticationSettings, &basic); err != nil {
			return nil, fmt.Errorf("error unmarshalling basic authentication settings: %w", err)
		}
		config.AuthFlow = mcp.AuthFlowBasic
		config.Username = basic.User
		config.Password = basic.Password
	case remotestore.McpConnectionAuthenticationTypeHeaders:
		var headers remotestore.McpConnectionAuthenticationSettingsHeaders
		if err := json.Unmarshal(ts.AuthenticationSettings, &headers); err != nil {
			return nil, fmt.Errorf("error unmarshalling headers authentication settings: %w", err)
		}
		config.AuthFlow = mcp.AuthFlowHeader
		config.HeaderName = headers.Name
		config.HeaderValue = headers.Value
	}

	return config, nil
}

// httpHeaders converts a connection's configured headers for the transport.
func httpHeaders(configured []remotestore.McpConnectionHTTPHeader) []mcp.HTTPHeader {
	if len(configured) == 0 {
		return nil
	}
	headers := make([]mcp.HTTPHeader, 0, len(configured))
	for _, header := range configured {
		headers = append(headers, mcp.HTTPHeader{Name: header.Name, Value: header.Value})
	}
	return headers
}

// GetSubscriptions reads a connection's subscriptions from the configuration
// server, so a runtime node routes the same way the control plane does.
func (cs *McpConnectionStore) GetSubscriptions(ctx context.Context, connectionID string) ([]*mcp.Subscription, error) {
	var stored []*remotestore.McpConnectionSubscription
	if err := cs.rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/mcpconnections/%s/subscriptions", url.PathEscape(connectionID)),
		Target: &stored,
	}); err != nil {
		return nil, fmt.Errorf("error fetching subscriptions: %w", err)
	}

	out := make([]*mcp.Subscription, 0, len(stored))
	for _, sub := range stored {
		criteria := make([]mcp.Tag, 0, len(sub.Criteria))
		for _, c := range sub.Criteria {
			criteria = append(criteria, mcp.Tag{Name: c.Name, Value: c.Value})
		}
		out = append(out, &mcp.Subscription{ID: sub.ID, Name: sub.Name, Criteria: criteria})
	}
	return out, nil
}

var _ mcp.SubscriptionStore = (*McpConnectionStore)(nil)
