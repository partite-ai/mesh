package configuration_test

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/optional"
)

// Configured headers are part of the connection, so they have to survive a write
// and come back on both the single read and the listing.
func TestMcpConnectionHTTPHeadersRoundTrip(t *testing.T) {
	txDB := setup(t)
	ctx := context.Background()
	connections := configuration.NewMcpConnectionQueries(txDB)

	headers := []configuration.McpConnectionHTTPHeader{
		{Name: "X-Tenant-Id", Value: "acme"},
		{Name: "X-Api-Version", Value: "3"},
	}

	created, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.McpConnection, error) {
		return connections.CreateMcpConnection(ctx, &configuration.McpConnectionCreateParams{
			Name: "headers",
			Transport: &configuration.McpConnectionTransportHTTP{
				URL:                "https://mcp.example.com/mcp",
				AuthenticationType: configuration.McpConnectionAuthenticationTypeNone,
				Headers:            headers,
			},
		})
	})
	if err != nil {
		t.Fatalf("CreateMcpConnection: %v", err)
	}

	assertHeaders := func(t *testing.T, label string, connection *configuration.McpConnection) {
		t.Helper()
		transport, ok := connection.Transport.(*configuration.McpConnectionTransportHTTP)
		if !ok {
			t.Fatalf("%s: transport is %T", label, connection.Transport)
		}
		if len(transport.Headers) != len(headers) {
			t.Fatalf("%s: headers = %+v, want %+v", label, transport.Headers, headers)
		}
		for i, want := range headers {
			if transport.Headers[i] != want {
				t.Errorf("%s: header %d = %+v, want %+v", label, i, transport.Headers[i], want)
			}
		}
	}

	assertHeaders(t, "create", created)

	fetched, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.McpConnection, error) {
		return connections.GetMcpConnectionByID(ctx, created.ID)
	})
	if err != nil {
		t.Fatalf("GetMcpConnectionByID: %v", err)
	}
	assertHeaders(t, "read", fetched)

	// At this layer a transport is written wholesale, so a transport with no
	// headers clears them. Carrying them forward when the API omits them is the
	// resolver's job; see TestResolvedHTTPHeadersTriState.
	updated, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.McpConnection, error) {
		return connections.UpdateMcpConnection(ctx, created.ID, &configuration.McpConnectionUpdateParams{
			Transport: optional.Of[configuration.McpConnectionTransport](&configuration.McpConnectionTransportHTTP{
				URL:                "https://mcp.example.com/mcp",
				AuthenticationType: configuration.McpConnectionAuthenticationTypeNone,
			}),
		})
	})
	if err != nil {
		t.Fatalf("UpdateMcpConnection: %v", err)
	}
	transport, ok := updated.Transport.(*configuration.McpConnectionTransportHTTP)
	if !ok {
		t.Fatalf("transport is %T", updated.Transport)
	}
	if len(transport.Headers) != 0 {
		t.Errorf("headers = %+v, want none after being replaced", transport.Headers)
	}
}
