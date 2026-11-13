package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/partite-ai/mesh/pkg/credential"
)

// The methods of an MCP connection's credential. Each has a matching AuthFlow.
const (
	CredentialMethodOAuthAuthorizationCode = "oauth_authorization_code"
	CredentialMethodOAuthClientCredentials = "oauth_client_credentials"
	CredentialMethodBasic                  = "basic"
	CredentialMethodHeader                 = "header"
)

// BasicCredentialMetadata is the metadata of a basic credential. The password
// is its SecretRolePassword.
type BasicCredentialMetadata struct {
	Username string `json:"username"`
}

// HeaderCredentialMetadata is the metadata of a header credential. The value
// is its SecretRoleValue.
type HeaderCredentialMetadata struct {
	Name string `json:"name"`
}

// ConnectionCredentialOwnerKind is the owner kind of an MCP connection's
// credential.
const ConnectionCredentialOwnerKind credential.OwnerKind = "mcp_connection"

// ConnectionCredentialKey is the key of an MCP connection's credential. A
// connection has at most one.
func ConnectionCredentialKey(connectionID string) credential.Key {
	return credential.Key{
		Owner: credential.Owner{Kind: ConnectionCredentialOwnerKind, ID: connectionID},
		Name:  "authentication",
	}
}

// UseStoredCredential sets cfg up to authenticate with the credential stored
// for its connection under flow.
func UseStoredCredential(ctx context.Context, service credential.Service, flow AuthFlow, cfg *StreamableHTTPConfig) error {
	key := ConnectionCredentialKey(cfg.ID)
	cfg.AuthFlow = flow
	switch flow {
	case AuthFlowOAuthAuthorizationCode, AuthFlowOAuthClientCredentials:
		cfg.Tokens = NewCredentialTokens(service, key)
	case AuthFlowBasic:
		var metadata BasicCredentialMetadata
		password, err := storedCredential(ctx, service, key, &metadata, credential.SecretRolePassword)
		if err != nil {
			return fmt.Errorf("read the basic authentication credentials: %w", err)
		}
		cfg.Username = metadata.Username
		cfg.Password = string(password)
	case AuthFlowHeader:
		var metadata HeaderCredentialMetadata
		value, err := storedCredential(ctx, service, key, &metadata, credential.SecretRoleValue)
		if err != nil {
			return fmt.Errorf("read the header authentication credentials: %w", err)
		}
		cfg.HeaderName = metadata.Name
		cfg.HeaderValue = string(value)
	}
	return nil
}

// storedCredential reads a credential's metadata into metadata and returns
// its secret in role.
func storedCredential(ctx context.Context, service credential.Service, key credential.Key, metadata any, role credential.SecretRole) ([]byte, error) {
	described, err := service.Describe(ctx, key)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(described.Metadata, metadata); err != nil {
		return nil, fmt.Errorf("read the credential's metadata: %w", err)
	}
	return service.Secret(ctx, key, role)
}
