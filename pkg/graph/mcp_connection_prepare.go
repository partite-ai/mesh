package graph

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
)

// mcpAuthenticationType is the authentication type an auth flow stores as.
func mcpAuthenticationType(flow model.McpAuthFlow) configuration.McpConnectionAuthenticationType {
	switch flow {
	case model.McpAuthFlowOauth2AuthorizationCode:
		return configuration.McpConnectionAuthenticationTypeOAuthAuthorizationCode
	case model.McpAuthFlowOauth2ClientCredentials:
		return configuration.McpConnectionAuthenticationTypeOAuthClientCredentials
	case model.McpAuthFlowBasic:
		return configuration.McpConnectionAuthenticationTypeBasic
	case model.McpAuthFlowHeader:
		return configuration.McpConnectionAuthenticationTypeHeaders
	default:
		return configuration.McpConnectionAuthenticationTypeNone
	}
}

// checkMcpConnectionURL refuses an MCP server URL with credentials in it.
// Basic and header credentials are given on their own and kept secret.
func checkMcpConnectionURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return validationError("url must be a URL")
	}
	// A URL is shown and logged where a secret must not be.
	if parsed.User != nil {
		return validationError("url can't hold credentials; give them as basicCredentials or headerCredentials")
	}
	return nil
}

// createMcpConnectionPrepared is a connection to write, with the credential
// supplied for it.
type createMcpConnectionPrepared struct {
	transport  configuration.McpConnectionTransport
	credential preparedMcpCredential
}

func (r *mutationResolver) prepareCreateMcpConnection(ctx context.Context, input model.NewMcpConnection) (createMcpConnectionPrepared, error) {
	var transport configuration.McpConnectionTransport
	switch input.Transport {
	case model.McpTransportHTTP:
		http := input.HTTPTransport.Value()
		if http == nil {
			return createMcpConnectionPrepared{}, fmt.Errorf("HTTP transport settings are required for HTTP connections")
		}
		if err := checkMcpConnectionURL(http.URL); err != nil {
			return createMcpConnectionPrepared{}, err
		}
		headers, err := configuredHTTPHeaders(http.Headers.Value())
		if err != nil {
			return createMcpConnectionPrepared{}, err
		}
		transport = &configuration.McpConnectionTransportHTTP{
			URL:                http.URL,
			AuthenticationType: mcpAuthenticationType(http.AuthFlow),
			Headers:            headers,
		}
	case model.McpTransportTunnel:
		transport = &configuration.McpConnectionTransportTunnel{}
	default:
		return createMcpConnectionPrepared{}, fmt.Errorf("unknown transport type: %s", input.Transport)
	}

	credential, err := r.mcpCredentialForTransport(ctx, transport, mcpCredentials{
		oauthClient:            input.OauthClientCredentials.Value(),
		oauthAuthorizationCode: input.OauthAuthorizationCodeCredentials.Value(),
		basic:                  input.BasicCredentials.Value(),
		header:                 input.HeaderCredentials.Value(),
	})
	if err != nil {
		return createMcpConnectionPrepared{}, err
	}
	return createMcpConnectionPrepared{transport: transport, credential: credential}, nil
}

// updateMcpConnectionPrepared is a change to a connection, with the
// credential supplied for the transport it ends up with.
type updateMcpConnectionPrepared struct {
	// existing is the connection as the change was prepared against.
	existing *configuration.McpConnection
	// transport is the transport the change sets, if it sets one.
	transport  optional.Optional[configuration.McpConnectionTransport]
	credential preparedMcpCredential
}

func (r *mutationResolver) prepareUpdateMcpConnection(ctx context.Context, mcpConnectionID common.EntityID[configuration.McpConnection], input *model.UpdateMcpConnection) (updateMcpConnectionPrepared, error) {
	if input == nil {
		return updateMcpConnectionPrepared{}, errors.New("input is required")
	}
	existing, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*configuration.McpConnection, error) {
		return r.mcpConnectionQueries.GetMcpConnectionByID(ctx, mcpConnectionID)
	})
	if err != nil {
		log.Error(ctx, "failed to get mcp connection", "mcpConnectionID", mcpConnectionID, "error", err)
		return updateMcpConnectionPrepared{}, fmt.Errorf("failed to get MCP connection: %w", err)
	}
	prepared := updateMcpConnectionPrepared{existing: existing}

	// HTTP settings without a transport change the settings of an HTTP
	// connection. Making another kind of connection HTTP takes the transport.
	kind := input.Transport.Value()
	if kind == nil && input.HTTPTransport.Value() != nil {
		if _, ok := existing.Transport.(*configuration.McpConnectionTransportHTTP); !ok {
			return updateMcpConnectionPrepared{}, errors.New("httpTransport changes an HTTP connection; set transport to HTTP to make this connection HTTP")
		}
		http := model.McpTransportHTTP
		kind = &http
	}
	if kind != nil {
		switch *kind {
		case model.McpTransportHTTP:
			http := input.HTTPTransport.Value()
			if http == nil {
				return updateMcpConnectionPrepared{}, fmt.Errorf("HTTP transport settings are required for HTTP connections")
			}
			if err := checkMcpConnectionURL(http.URL); err != nil {
				return updateMcpConnectionPrepared{}, err
			}
			headers, err := resolvedHTTPHeaders(http.Headers, existing)
			if err != nil {
				return updateMcpConnectionPrepared{}, err
			}
			prepared.transport = optional.Of[configuration.McpConnectionTransport](&configuration.McpConnectionTransportHTTP{
				URL:                http.URL,
				AuthenticationType: mcpAuthenticationType(http.AuthFlow),
				Headers:            headers,
			})
		case model.McpTransportTunnel:
			prepared.transport = optional.Of[configuration.McpConnectionTransport](&configuration.McpConnectionTransportTunnel{})
		default:
			return updateMcpConnectionPrepared{}, fmt.Errorf("unknown transport type: %s", *kind)
		}
	}

	transport := existing.Transport
	if prepared.transport.HasValue() {
		transport = prepared.transport.Value()
	}
	prepared.credential, err = r.mcpCredentialForTransport(ctx, transport, mcpCredentials{
		oauthClient:            input.OauthClientCredentials.Value(),
		oauthAuthorizationCode: input.OauthAuthorizationCodeCredentials.Value(),
		basic:                  input.BasicCredentials.Value(),
		header:                 input.HeaderCredentials.Value(),
	})
	if err != nil {
		return updateMcpConnectionPrepared{}, err
	}
	return prepared, nil
}
