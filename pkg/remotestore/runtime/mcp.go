package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

type McpConnectionStore struct {
	rsc               *remoteStoreClient
	credentials       credential.Service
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
	credentials credential.Service,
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
		credentials:       credentials,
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
		config, err := cs.streamableHTTPConfig(ctx, id, connectionInfo.TransportInfo)
		if err != nil {
			return nil, err
		}
		return mcp.NewStreamableHTTPConnection(*config), nil
	default:
		return nil, fmt.Errorf("unknown transport type: %s", connectionInfo.TransportType)
	}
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
	return cs.streamableHTTPConfig(ctx, id, connectionInfo.TransportInfo)
}

// streamableHTTPConfig assembles the connection configuration, with the
// connection's stored credential.
func (cs *McpConnectionStore) streamableHTTPConfig(ctx context.Context, id string, transportInfo json.RawMessage) (*mcp.StreamableHTTPConfig, error) {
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
		Poolable:     true,
		RoundTripper: cs.httpRoundTripper,
		Headers:      httpHeaders(ts.Headers),
	}

	flow := mcp.AuthFlowNone
	switch ts.AuthenticationType {
	case remotestore.McpConnectionAuthenticationTypeOAuthClientCredentials:
		flow = mcp.AuthFlowOAuthClientCredentials
	case remotestore.McpConnectionAuthenticationTypeOAuthAuthorizationCode:
		flow = mcp.AuthFlowOAuthAuthorizationCode
	case remotestore.McpConnectionAuthenticationTypeBasic:
		flow = mcp.AuthFlowBasic
	case remotestore.McpConnectionAuthenticationTypeHeaders:
		flow = mcp.AuthFlowHeader
	}
	if err := mcp.UseStoredCredential(ctx, cs.credentials, flow, config); err != nil {
		return nil, err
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
