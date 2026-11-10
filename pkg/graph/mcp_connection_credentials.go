package graph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
)

// preparedMcpCredential is the credential supplied for an MCP connection,
// built for the way its transport authenticates.
type preparedMcpCredential struct {
	// method is the credential method the transport uses, or empty when it
	// uses none.
	method string
	// stored is the credential to store, or nil when none was supplied.
	stored *credential.Credential
	// exchangeID is the OAuth exchange stored was read from, which storing it
	// consumes.
	exchangeID string
}

// mcpCredentialForTransport builds the credential supplied for an MCP
// connection whose transport is now transport. It finds the token endpoint of
// client credentials, and reads a completed authorization without consuming
// it, so it waits on the authorization server with no transaction open.
func (r *Resolver) mcpCredentialForTransport(ctx context.Context, transport configuration.McpConnectionTransport, supplied mcpCredentials) (preparedMcpCredential, error) {
	http, ok := transport.(*configuration.McpConnectionTransportHTTP)
	if !ok || http.AuthenticationType == configuration.McpConnectionAuthenticationTypeNone {
		return preparedMcpCredential{}, nil
	}
	prepared := preparedMcpCredential{method: mcpCredentialMethod(http.AuthenticationType)}
	stored, err := r.mcpCredentialFromInput(ctx, http.URL, prepared.method, supplied)
	if err != nil {
		return preparedMcpCredential{}, err
	}
	prepared.stored = stored
	if stored != nil && prepared.method == mcp.CredentialMethodOAuthAuthorizationCode {
		prepared.exchangeID = supplied.oauthAuthorizationCode.ExchangeID
	}
	return prepared, nil
}

// storeMcpCredential stores the credential prepared for an MCP connection. A
// connection that no longer authenticates the way its stored credential does
// loses it. A credential read from an OAuth exchange consumes the exchange,
// so it is stored only once.
//
// It runs before the change to the connection commits, so a connection is
// never left using a credential that was not stored.
func (r *Resolver) storeMcpCredential(ctx context.Context, connectionID common.EntityID[configuration.McpConnection], prepared preparedMcpCredential) error {
	key := mcp.ConnectionCredentialKey(connectionID.ExternalRepresentation())
	if prepared.method == "" {
		return r.credentials.Delete(ctx, key)
	}

	method := prepared.method
	if stored := prepared.stored; stored != nil {
		if prepared.exchangeID != "" {
			if _, _, err := r.oauthClient.ConsumeExchange(ctx, prepared.exchangeID); err != nil {
				log.Error(ctx, "failed to consume OAuth exchange", "exchangeID", prepared.exchangeID, "error", err)
				return fmt.Errorf("failed to read OAuth exchange: %w", err)
			}
		}
		if err := r.credentials.Put(ctx, key, stored); err != nil {
			log.Error(ctx, "failed to store MCP connection credentials", "connectionID", connectionID, "error", err)
			return fmt.Errorf("failed to store the connection's credentials: %w", err)
		}
		return nil
	}

	described, err := r.credentials.Describe(ctx, key)
	if errors.Is(err, credential.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if described.Method != method {
		return r.credentials.Delete(ctx, key)
	}
	return nil
}

// mcpCredentialMethod is the credential method an authentication type uses.
func mcpCredentialMethod(authType configuration.McpConnectionAuthenticationType) string {
	switch authType {
	case configuration.McpConnectionAuthenticationTypeOAuthAuthorizationCode:
		return mcp.CredentialMethodOAuthAuthorizationCode
	case configuration.McpConnectionAuthenticationTypeOAuthClientCredentials:
		return mcp.CredentialMethodOAuthClientCredentials
	case configuration.McpConnectionAuthenticationTypeBasic:
		return mcp.CredentialMethodBasic
	case configuration.McpConnectionAuthenticationTypeHeaders:
		return mcp.CredentialMethodHeader
	}
	return ""
}

// mcpCredentialFromInput builds the credential supplied for a connection to
// endpoint that authenticates with method. It returns nil when none of that
// kind was supplied. An authorization code exchange is read, not consumed.
func (r *Resolver) mcpCredentialFromInput(ctx context.Context, endpoint string, method string, supplied mcpCredentials) (*credential.Credential, error) {
	switch {
	case method == mcp.CredentialMethodOAuthClientCredentials && supplied.oauthClient != nil:
		targetURL, err := url.Parse(endpoint)
		if err != nil {
			return nil, fmt.Errorf("invalid URL: %w", err)
		}
		authURLs, err := r.oauthClient.GetAuthURLs(ctx, targetURL)
		if err != nil {
			log.Error(ctx, "failed to get auth URLs", "url", endpoint, "error", err)
			return nil, fmt.Errorf("failed to get auth URLs: %w", err)
		}
		stored := &credential.Credential{
			Method: method,
			OAuth: &credential.OAuth{
				Grant:                   credential.GrantTypeClientCredentials,
				TokenURL:                authURLs.TokenEndpoint,
				ClientID:                supplied.oauthClient.ClientID,
				Scopes:                  supplied.oauthClient.Scopes.Value(),
				TokenEndpointAuthMethod: authURLs.TokenEndpointAuthMethod,
			},
		}
		if supplied.oauthClient.ClientSecret != "" {
			stored.Secrets = map[credential.SecretRole][]byte{credential.SecretRoleClientSecret: []byte(supplied.oauthClient.ClientSecret)}
		}
		return stored, nil

	case method == mcp.CredentialMethodOAuthAuthorizationCode && supplied.oauthAuthorizationCode != nil:
		exchangeID := supplied.oauthAuthorizationCode.ExchangeID
		clientInfo, token, err := r.oauthClient.PeekExchange(ctx, exchangeID)
		if err != nil {
			log.Error(ctx, "failed to read OAuth exchange", "exchangeID", exchangeID, "error", err)
			return nil, fmt.Errorf("failed to read OAuth exchange: %w", err)
		}
		stored := &credential.Credential{
			Method: method,
			OAuth: &credential.OAuth{
				Grant:                   credential.GrantTypeAuthorizationCode,
				TokenURL:                clientInfo.TokenURL,
				ClientID:                clientInfo.ClientID,
				Scopes:                  clientInfo.Scopes,
				TokenEndpointAuthMethod: clientInfo.TokenEndpointAuthMethod,
				ClientExpiry:            clientInfo.Expiry.Value(),
			},
			Token: token,
		}
		if clientInfo.ClientSecret != "" {
			stored.Secrets = map[credential.SecretRole][]byte{credential.SecretRoleClientSecret: []byte(clientInfo.ClientSecret)}
		}
		return stored, nil

	case method == mcp.CredentialMethodBasic && supplied.basic != nil:
		metadata, err := json.Marshal(mcp.BasicCredentialMetadata{Username: supplied.basic.Username})
		if err != nil {
			return nil, err
		}
		return &credential.Credential{
			Method:   method,
			Metadata: metadata,
			Secrets:  map[credential.SecretRole][]byte{credential.SecretRolePassword: []byte(supplied.basic.Password)},
		}, nil

	case method == mcp.CredentialMethodHeader && supplied.header != nil:
		metadata, err := json.Marshal(mcp.HeaderCredentialMetadata{Name: supplied.header.Name})
		if err != nil {
			return nil, err
		}
		return &credential.Credential{
			Method:   method,
			Metadata: metadata,
			Secrets:  map[credential.SecretRole][]byte{credential.SecretRoleValue: []byte(supplied.header.Value)},
		}, nil
	}
	return nil, nil
}
