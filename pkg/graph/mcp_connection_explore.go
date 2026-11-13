package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
)

// An interactive call cannot suspend the way an agent run can, so exploring is
// bounded where the agent path is not. A tunnel whose relays are all offline would
// otherwise hold a request open for as long as the client would wait for it.
const (
	mcpBrowseTimeout = 30 * time.Second
	mcpInvokeTimeout = 2 * time.Minute
)

// describeExploreTimeout explains a deadline the exploration hit, rather than
// handing back a bare context error.
//
// The caller's own cancellation is left alone: that one the caller already knows
// about.
func describeExploreTimeout(ctx, timeoutCtx context.Context, limit time.Duration, err error) error {
	if timeoutCtx.Err() == nil || ctx.Err() != nil {
		return err
	}
	return perrors.WithMessage(err, fmt.Sprintf(
		"The server did not answer within %s. For a tunnel this usually means no relay is attached to serve it.",
		limit))
}

// mcpCredentials is the credential choice a caller supplied in place of a
// connection's own. At most one kind may be given, and none of them together
// with none.
type mcpCredentials struct {
	oauthClient            *model.McpConnectionOauthClientCredentials
	oauthAuthorizationCode *model.McpConnectionOauthAuthorizationCodeCredentials
	basic                  *model.McpConnectionBasicCredentials
	header                 *model.McpConnectionHeaderCredentials
	none                   bool
}

// supplied counts the kinds given, which is what tells apart "use the
// connection's own" from a request that cannot be resolved.
func (c mcpCredentials) supplied() int {
	count := 0
	for _, given := range []bool{
		c.oauthClient != nil,
		c.oauthAuthorizationCode != nil,
		c.basic != nil,
		c.header != nil,
	} {
		if given {
			count++
		}
	}
	return count
}

func (c mcpCredentials) validate() error {
	switch {
	case c.supplied() > 1:
		return perrors.New("at most one kind of credentials may be supplied")
	case c.supplied() > 0 && c.none:
		return perrors.New("noCredentials cannot be combined with supplied credentials")
	}
	return nil
}

// mcpSettingsOverrides is the GraphQL overrides input in the form the resolvers
// work with.
type mcpSettingsOverrides struct {
	targetURL      *string
	headers        []*model.McpConnectionHTTPHeaderInput
	replaceHeaders bool
	credentials    mcpCredentials
	tags           []mcp.Tag
}

// replacesAnything reports whether the caller replaced any part of the
// connection's HTTP settings. Nothing replaced means the connection is exercised
// as it is stored, whatever transport it uses.
func (o *mcpSettingsOverrides) replacesAnything() bool {
	return o.targetURL != nil || o.replaceHeaders || o.credentials.supplied() > 0 || o.credentials.none
}

func readMcpSettingsOverrides(in *model.McpConnectionSettingsOverrides) *mcpSettingsOverrides {
	out := &mcpSettingsOverrides{}
	if in == nil {
		return out
	}

	out.targetURL = in.TargetURL.Value()
	out.headers, out.replaceHeaders = in.Headers.ValueOK()
	out.credentials = mcpCredentials{
		oauthClient:            in.OauthClientCredentials.Value(),
		oauthAuthorizationCode: in.OauthAuthorizationCodeCredentials.Value(),
		basic:                  in.BasicCredentials.Value(),
		header:                 in.HeaderCredentials.Value(),
		none:                   in.NoCredentials.Value() != nil && *in.NoCredentials.Value(),
	}
	for _, tag := range in.Tags.Value() {
		if tag == nil {
			continue
		}
		out.tags = append(out.tags, mcp.Tag{Name: tag.Name, Value: tag.Value})
	}
	return out
}

// prepareMcpExplore resolves the server an exploration runs against: a stored
// connection, a stored connection with pieces of it replaced, or settings
// supplied in place of a connection that does not exist yet. It reads what it
// needs in transactions of its own, and returns none open, so the exploration
// can wait on the server.
func (r *Resolver) prepareMcpExplore(
	ctx context.Context,
	connectionID *common.EntityID[configuration.McpConnection],
	overrides *model.McpConnectionSettingsOverrides,
) (*mcp.PreparedExplore, error) {
	settings := readMcpSettingsOverrides(overrides)
	if err := settings.credentials.validate(); err != nil {
		return nil, err
	}

	if !settings.replacesAnything() {
		if connectionID == nil {
			return nil, perrors.New("supply mcpConnectionID, or overrides describing a connection")
		}
		return tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*mcp.PreparedExplore, error) {
			connection, err := r.mcpConnectionStore.GetConnection(ctx, connectionID.ExternalRepresentation())
			if err != nil {
				log.Error(ctx, "failed to load MCP connection", "mcpConnectionID", connectionID, "error", err)
				return nil, perrors.WithMessage(err, "This MCP connection cannot be read.")
			}
			return r.gateway.PrepareExplore(ctx, mcp.ExploreTarget{Connection: connection, Tags: settings.tags})
		})
	}

	// Settings in place of a stored connection make an HTTP connection, which
	// needs nothing more from storage.
	config, err := r.mcpHTTPConfig(ctx, connectionID, settings)
	if err != nil {
		return nil, err
	}
	return r.gateway.PrepareExplore(ctx, mcp.ExploreTarget{
		Connection: mcp.NewStreamableHTTPConnection(*config),
		Tags:       settings.tags,
	})
}

// mcpHTTPConfig assembles an HTTP connection's configuration from the stored one
// and whatever the caller replaced. It reads the stored one in a transaction of
// its own, so the credentials it applies can be fetched with none open.
//
// Without a stored connection everything comes from the overrides, which is how a
// connection still being configured is exercised.
//
// Replacing a stored connection's settings needs configuration:write. The stored
// credentials are used with whatever the caller replaced, so a caller who can
// only read could otherwise send them to an endpoint of its own.
func (r *Resolver) mcpHTTPConfig(
	ctx context.Context,
	connectionID *common.EntityID[configuration.McpConnection],
	settings *mcpSettingsOverrides,
) (*mcp.StreamableHTTPConfig, error) {
	config := &mcp.StreamableHTTPConfig{RoundTripper: r.mcpRoundTripper}
	if connectionID != nil {
		if settings.replacesAnything() && !r.scopeChecker.CheckScope(ctx, authz.ScopeConfigurationWrite, "") {
			return nil, fmt.Errorf("unauthorized: replacing a stored connection's settings needs scope %s", authz.ScopeConfigurationWrite)
		}
		configStore, ok := r.mcpConnectionStore.(mcp.StreamableHTTPConfigStore)
		if !ok {
			return nil, perrors.New("this deployment cannot read stored MCP connections")
		}
		stored, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*mcp.StreamableHTTPConfig, error) {
			return configStore.GetStreamableHTTPConfig(ctx, connectionID.ExternalRepresentation())
		})
		if err != nil {
			log.Error(ctx, "failed to load MCP connection", "mcpConnectionID", connectionID, "error", err)
			return nil, perrors.WithMessage(err, "This MCP connection cannot be exercised with replaced settings.")
		}
		config = stored
	}

	if settings.targetURL != nil {
		parsedURL, err := url.Parse(*settings.targetURL)
		if err != nil {
			log.Error(ctx, "failed to parse target URL", "url", *settings.targetURL, "error", err)
			return nil, fmt.Errorf("invalid URL: %w", err)
		}
		if !parsedURL.IsAbs() {
			return nil, perrors.New("URL must be absolute")
		}
		config.Endpoint = parsedURL
	}
	if config.Endpoint == nil {
		return nil, perrors.New("the connection has no endpoint")
	}

	if settings.replaceHeaders {
		// Supplied replaces rather than adds, so a header the caller removed from
		// the form is removed here too. An empty list sends none.
		config.Headers = nil
		for _, header := range settings.headers {
			if header == nil {
				continue
			}
			config.Headers = append(config.Headers, mcp.HTTPHeader{Name: header.Name, Value: header.Value})
		}
	}

	if err := r.applyMcpCredentials(ctx, config, settings.credentials); err != nil {
		return nil, err
	}
	return config, nil
}

// applyMcpCredentials replaces a configuration's credentials with the ones
// supplied.
//
// Whatever the stored connection had has to be cleared along with it, or it would
// authenticate the call instead of what the caller asked for. The supplied
// credential is kept in memory for this one call.
func (r *Resolver) applyMcpCredentials(ctx context.Context, config *mcp.StreamableHTTPConfig, creds mcpCredentials) error {
	var flow mcp.AuthFlow
	var method string
	switch {
	case creds.none:
		config.AuthFlow = mcp.AuthFlowNone
		config.Tokens = nil
		return nil
	case creds.oauthClient != nil:
		flow, method = mcp.AuthFlowOAuthClientCredentials, mcp.CredentialMethodOAuthClientCredentials
	case creds.oauthAuthorizationCode != nil:
		flow, method = mcp.AuthFlowOAuthAuthorizationCode, mcp.CredentialMethodOAuthAuthorizationCode
	case creds.basic != nil:
		flow, method = mcp.AuthFlowBasic, mcp.CredentialMethodBasic
	case creds.header != nil:
		flow, method = mcp.AuthFlowHeader, mcp.CredentialMethodHeader
	default:
		return nil
	}

	supplied, err := r.mcpCredentialFromInput(ctx, config.Endpoint.String(), method, creds)
	if err != nil {
		if creds.oauthAuthorizationCode != nil {
			return perrors.WithMessage(err, "This authorization has not completed, so there is no token to use.")
		}
		return err
	}
	// The exchange's token is used but never renewed here: a provider that
	// rotates refresh tokens would retire the one the exchange holds, which
	// is what the connection stores when it is saved.
	if supplied.Token != nil {
		token := *supplied.Token
		token.RefreshToken = ""
		supplied.Token = &token
	}
	held := credential.NewStoreService(credential.NewMemoryStore(), &http.Client{Transport: r.mcpRoundTripper})
	if err := held.Put(ctx, mcp.ConnectionCredentialKey(config.ID), supplied); err != nil {
		return err
	}
	config.Tokens = nil
	config.Username, config.Password = "", ""
	config.HeaderName, config.HeaderValue = "", ""
	return mcp.UseStoredCredential(ctx, held, flow, config)
}

// orEmptyArguments stands in for arguments a caller left out. A tool that takes
// none is called with an empty object rather than with null, which some servers
// reject.
func orEmptyArguments(arguments any) any {
	if arguments == nil {
		return map[string]any{}
	}
	return arguments
}

// mcpToolModels converts tool definitions for GraphQL.
func mcpToolModels(definitions []*mcp.ToolDefinition) []*model.McpConnectionTool {
	tools := make([]*model.McpConnectionTool, 0, len(definitions))
	for _, definition := range definitions {
		if definition == nil {
			continue
		}
		tools = append(tools, &model.McpConnectionTool{
			Name:        definition.Name,
			Title:       nonEmpty(definition.Title),
			Description: nonEmpty(definition.Description),
			// A server that published no schema still has arguments of some shape;
			// an empty object says "nothing known" without the field being null.
			InputSchema:  orEmptySchema(definition.InputSchema),
			OutputSchema: schemaOrNil(definition.OutputSchema),
			Annotations: &model.McpConnectionToolAnnotations{
				Title:       nonEmpty(definition.Annotations.Title),
				ReadOnly:    definition.Annotations.ReadOnlyHint,
				Destructive: definition.Annotations.DestructiveHint,
				Idempotent:  definition.Annotations.IdempotentHint,
				OpenWorld:   definition.Annotations.OpenWorldHint,
			},
		})
	}
	return tools
}

func nonEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// orEmptySchema and schemaOrNil hand a schema to GraphQL as the bytes the
// server wrote, which the JSON scalar writes out as they are.
func orEmptySchema(schema json.RawMessage) any {
	if len(schema) == 0 {
		return json.RawMessage(`{}`)
	}
	return schema
}

func schemaOrNil(schema json.RawMessage) any {
	if len(schema) == 0 {
		return nil
	}
	return schema
}

// mcpToolInvocationResult renders what a server answered.
//
// The content blocks are passed through in MCP's own form: an explorer is asking
// what the server said, and mesh's rendering of it into runtime values would
// answer a different question.
func mcpToolInvocationResult(result *sdk.CallToolResult) (*model.McpToolInvocationResult, error) {
	// A tool may legitimately return nothing, and marshalling a nil slice would
	// give null, which a non-null field cannot carry.
	content := []byte("[]")
	if result.Content != nil {
		marshalled, err := json.Marshal(result.Content)
		if err != nil {
			return nil, fmt.Errorf("failed to render the tool's content: %w", err)
		}
		content = marshalled
	}

	return &model.McpToolInvocationResult{
		IsError:           result.IsError,
		Content:           json.RawMessage(content),
		StructuredContent: result.StructuredContent,
	}, nil
}

// relayModels converts the relays serving a subscription for GraphQL.
func relayModels(sessions []*mcp.RelaySession) ([]*model.McpTunnelRelay, error) {
	relays := make([]*model.McpTunnelRelay, 0, len(sessions))
	for _, session := range sessions {
		if session == nil {
			continue
		}
		keyID, err := common.ParseID[configuration.McpConnectionTunnelKey](session.TunnelKeyID)
		if err != nil {
			return nil, fmt.Errorf("a relay has an unreadable tunnel key id: %w", err)
		}
		relays = append(relays, &model.McpTunnelRelay{
			AttachedAt:     session.CreatedAt,
			RemoteAddress:  session.RemoteAddr,
			ForwardedFor:   nonEmpty(session.ForwardedFor),
			TunnelKeyID:    keyID,
			TunnelKeyLabel: session.TunnelKeyLabel,
			ClientName:     nonEmpty(session.ClientName),
			ClientVersion:  nonEmpty(session.ClientVersion),
			Tools:          mcpToolModels(session.Tools),
		})
	}
	return relays, nil
}
