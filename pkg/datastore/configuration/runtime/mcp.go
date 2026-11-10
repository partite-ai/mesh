package runtime

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/httptransport"
	"github.com/partite-ai/mesh/pkg/mcp"
)

type McpConnectionStore struct {
	mcpConnectionQueries configuration.McpConnectionQueries
	credentials          credential.Service
	requestStore         mcp.QueueRequestStore
	relaySessionStore    mcp.RelaySessionStore
	tunnelStore          *McpTunnelStore
	roundTripper         http.RoundTripper
}

var _ mcp.ConnectionStore = (*McpConnectionStore)(nil)
var _ mcp.StreamableHTTPConfigStore = (*McpConnectionStore)(nil)

func NewMcpConnectionStore(
	db *tx.DB,
	credentials credential.Service,
	requestStore mcp.QueueRequestStore,
	relaySessionStore mcp.RelaySessionStore,
	roundTripper http.RoundTripper,
) *McpConnectionStore {
	mcpConnectionQueries := configuration.NewMcpConnectionQueries(db)
	if roundTripper == nil {
		roundTripper = httptransport.Shared
	}
	return &McpConnectionStore{
		mcpConnectionQueries: mcpConnectionQueries,
		credentials:          credentials,
		requestStore:         requestStore,
		relaySessionStore:    relaySessionStore,
		tunnelStore:          NewMcpTunnelStore(db),
		roundTripper:         roundTripper,
	}
}

func (cs *McpConnectionStore) GetConnection(ctx context.Context, id string) (mcp.Connection, error) {
	connectionID, err := common.ParseID[configuration.McpConnection](id)
	if err != nil {
		return nil, err
	}
	connection, err := cs.mcpConnectionQueries.GetMcpConnectionByID(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	switch ct := connection.Transport.(type) {
	case *configuration.McpConnectionTransportTunnel:
		return mcp.NewTunnelConnection(id, cs.requestStore, cs.relaySessionStore, cs.tunnelStore), nil
	case *configuration.McpConnectionTransportHTTP:
		config, err := cs.streamableHTTPConfig(ctx, id, ct)
		if err != nil {
			return nil, err
		}
		return mcp.NewStreamableHTTPConnection(*config), nil
	default:
		return nil, fmt.Errorf("unknown transport type: %s", connection.Transport)
	}
}

// GetStreamableHTTPConfig returns the configuration behind a stored HTTP
// connection, so a caller can test a variation of it without rebuilding the
// credential storage it depends on.
func (cs *McpConnectionStore) GetStreamableHTTPConfig(ctx context.Context, id string) (*mcp.StreamableHTTPConfig, error) {
	connectionID, err := common.ParseID[configuration.McpConnection](id)
	if err != nil {
		return nil, err
	}
	connection, err := cs.mcpConnectionQueries.GetMcpConnectionByID(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	transport, ok := connection.Transport.(*configuration.McpConnectionTransportHTTP)
	if !ok {
		return nil, fmt.Errorf("connection %s does not use an HTTP transport", id)
	}
	return cs.streamableHTTPConfig(ctx, id, transport)
}

// streamableHTTPConfig assembles the connection configuration, with the
// connection's stored credential.
func (cs *McpConnectionStore) streamableHTTPConfig(
	ctx context.Context,
	id string,
	transport *configuration.McpConnectionTransportHTTP,
) (*mcp.StreamableHTTPConfig, error) {
	endpointURL, err := url.Parse(transport.URL)
	if err != nil {
		return nil, err
	}

	config := &mcp.StreamableHTTPConfig{
		ID:       id,
		Endpoint: endpointURL,
		// The stored configuration, so its transport may be kept open between
		// uses. A configuration assembled for one operation is not.
		Poolable:     true,
		RoundTripper: cs.roundTripper,
		Headers:      httpHeaders(transport.Headers),
	}

	flow := mcp.AuthFlowNone
	switch transport.AuthenticationType {
	case configuration.McpConnectionAuthenticationTypeOAuthClientCredentials:
		flow = mcp.AuthFlowOAuthClientCredentials
	case configuration.McpConnectionAuthenticationTypeOAuthAuthorizationCode:
		flow = mcp.AuthFlowOAuthAuthorizationCode
	case configuration.McpConnectionAuthenticationTypeBasic:
		flow = mcp.AuthFlowBasic
	case configuration.McpConnectionAuthenticationTypeHeaders:
		flow = mcp.AuthFlowHeader
	}
	if err := mcp.UseStoredCredential(ctx, cs.credentials, flow, config); err != nil {
		return nil, err
	}
	return config, nil
}

// httpHeaders converts a connection's configured headers for the transport.
func httpHeaders(configured []configuration.McpConnectionHTTPHeader) []mcp.HTTPHeader {
	if len(configured) == 0 {
		return nil
	}
	headers := make([]mcp.HTTPHeader, 0, len(configured))
	for _, header := range configured {
		headers = append(headers, mcp.HTTPHeader{Name: header.Name, Value: header.Value})
	}
	return headers
}
