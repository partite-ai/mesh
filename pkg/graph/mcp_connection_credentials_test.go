package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/mcp"
)

func httpTransport(authType configuration.McpConnectionAuthenticationType) *configuration.McpConnectionTransportHTTP {
	return &configuration.McpConnectionTransportHTTP{URL: "https://mcp.example/mcp", AuthenticationType: authType}
}

// storeSuppliedMcpCredential prepares the credential supplied for a
// connection with transport, and stores it, as a connection mutation does.
func storeSuppliedMcpCredential(ctx context.Context, r *Resolver, id configuration.McpConnectionID, transport configuration.McpConnectionTransport, supplied mcpCredentials) error {
	prepared, err := r.mcpCredentialForTransport(ctx, transport, supplied)
	if err != nil {
		return err
	}
	return r.storeMcpCredential(ctx, id, prepared)
}

// A connection's credential is stored as supplied, kept while the connection
// authenticates the same way, and removed when it no longer does.
func TestAnMcpConnectionCredentialFollowsItsAuthentication(t *testing.T) {
	ctx := context.Background()
	r, txDB := subscriptionResolver(t)
	id := subscriptionTestConnection(t, txDB, "creds")
	key := mcp.ConnectionCredentialKey(id.ExternalRepresentation())

	basic := httpTransport(configuration.McpConnectionAuthenticationTypeBasic)
	err := storeSuppliedMcpCredential(ctx, r, id, basic, mcpCredentials{basic: &model.McpConnectionBasicCredentials{Username: "ada", Password: "pw"}})
	if err != nil {
		t.Fatal(err)
	}
	if password, err := r.credentials.Secret(ctx, key, credential.SecretRolePassword); err != nil || string(password) != "pw" {
		t.Fatalf("password = %q, %v", password, err)
	}

	// An update that supplies nothing keeps it.
	if err := storeSuppliedMcpCredential(ctx, r, id, basic, mcpCredentials{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.credentials.Describe(ctx, key); err != nil {
		t.Fatalf("the credential was dropped: %v", err)
	}

	// Switching to header authentication without a header drops it.
	if err := storeSuppliedMcpCredential(ctx, r, id, httpTransport(configuration.McpConnectionAuthenticationTypeHeaders), mcpCredentials{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.credentials.Describe(ctx, key); !errors.Is(err, credential.ErrNotFound) {
		t.Fatalf("the basic credential survived a switch to headers: %v", err)
	}

	header := httpTransport(configuration.McpConnectionAuthenticationTypeHeaders)
	err = storeSuppliedMcpCredential(ctx, r, id, header, mcpCredentials{header: &model.McpConnectionHeaderCredentials{Name: "X-Key", Value: "k"}})
	if err != nil {
		t.Fatal(err)
	}
	// No authentication drops it too.
	if err := storeSuppliedMcpCredential(ctx, r, id, httpTransport(configuration.McpConnectionAuthenticationTypeNone), mcpCredentials{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.credentials.Describe(ctx, key); !errors.Is(err, credential.ErrNotFound) {
		t.Fatalf("the header credential survived turning authentication off: %v", err)
	}
}
