package runtime

import (
	"context"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
)

// A token refreshed while a tool call runs is stored at once, with no
// transaction of the call's, so it is kept even when the call is dropped.
func TestARefreshedTokenIsStoredOutsideTheCall(t *testing.T) {
	ctx := context.Background()
	db := migratedTestDB(t)
	store := NewMcpConnectionStore(db, nil, nil, nil)

	connections := configuration.NewMcpConnectionQueries(db)
	config, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (*mcp.StreamableHTTPConfig, error) {
		created, err := connections.CreateMcpConnection(ctx, &configuration.McpConnectionCreateParams{
			Name: "oauth",
			Transport: &configuration.McpConnectionTransportHTTP{
				URL:                "https://mcp.example.com/mcp",
				AuthenticationType: configuration.McpConnectionAuthenticationTypeOAuthAuthorizationCode,
			},
		})
		if err != nil {
			return nil, err
		}
		return store.GetStreamableHTTPConfig(ctx, created.ID.ExternalRepresentation())
	})
	if err != nil {
		t.Fatalf("set up the connection: %v", err)
	}

	refreshed := &oauth2.Token{
		AccessToken:  "new-access",
		RefreshToken: "new-refresh",
		Expiry:       time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC),
	}
	if err := config.TokenStore.StoreOAuthToken(ctx, refreshed); err != nil {
		t.Fatalf("store the refreshed token: %v", err)
	}

	got, err := config.TokenStore.GetOAuthToken(ctx)
	if err != nil {
		t.Fatalf("read the token: %v", err)
	}
	if got == nil || got.AccessToken != "new-access" || got.RefreshToken != "new-refresh" || !got.Expiry.Equal(refreshed.Expiry) {
		t.Fatalf("token = %+v, want the refreshed one", got)
	}
}
