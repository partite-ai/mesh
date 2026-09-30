package mcp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

const McpGatewayMetadataKey = "mcp_gateway_meta"

// toolNameInvokeArtifactOperation is handled internally for MCP artifacts and is
// never exposed to the model.
const toolNameInvokeArtifactOperation = "invoke_partite_artifact_operation"

// artifactMimeType marks an embedded resource that describes a Partite artifact
// rather than carrying content.
const artifactMimeType = "application/x-partite-artifact"

const notificationToolListChanged = "notifications/tools/list_changed"

type Gateway struct {
	connectionStore ConnectionStore
	pool            *ConnectionPool
	assetStore      asset.AssetStore
}

func NewGateway(
	connectionStore ConnectionStore,
	pool *ConnectionPool,
	assetStore asset.AssetStore,
) *Gateway {
	return &Gateway{
		connectionStore: connectionStore,
		pool:            pool,
		assetStore:      assetStore,
	}
}

func (g *Gateway) GetTools(ctx context.Context, connectionID string, convo conversation.Conversation) ([]*ToolDefinition, error) {
	if convo == nil {
		connection, err := g.connectionStore.GetConnection(ctx, connectionID)
		if err != nil {
			return nil, fmt.Errorf("failed to get connection: %w", err)
		}

		// With no conversation there are no tags, so an unconstrained subscription
		// is what serves this. Configuration listing tools has no conversation.
		return g.InspectTools(ctx, ExploreTarget{Connection: connection})
	}

	transport, release, err := g.conversationTransport(ctx, connectionID, convo)
	if err != nil {
		return nil, err
	}
	defer release()

	return transport.getTools(ctx)
}

func (g *Gateway) HandleToolRequest(ctx context.Context, req *externaltool.CallRequest) error {
	argJSON, err := serializable.AppendJSON(nil, req.Input)
	if err != nil {
		return fmt.Errorf("failed to marshal arguments: %w", err)
	}

	var toolName string
	var arguments any

	switch req.ToolURL.Scheme {
	case "mcp-artifact":
		toolName = toolNameInvokeArtifactOperation
		artifactURI := strings.TrimPrefix(req.ToolURL.EscapedPath(), "/")
		artifactURI, err = url.PathUnescape(artifactURI)
		if err != nil {
			return fmt.Errorf("failed to unescape artifact URI: %w", err)
		}
		arguments = map[string]any{
			"artifact_uri":   artifactURI,
			"operation_name": req.ToolURL.Fragment,
			"arguments":      json.RawMessage(argJSON),
		}
	case "mcp":
		toolName = strings.TrimPrefix(req.ToolURL.EscapedPath(), "/")
		toolName, err = url.PathUnescape(toolName)
		if err != nil {
			return fmt.Errorf("failed to unescape tool name: %w", err)
		}
		arguments = json.RawMessage(argJSON)
	default:
		return fmt.Errorf("unsupported tool URL scheme: %s", req.ToolURL.Scheme)
	}

	transport, release, err := g.conversationTransport(ctx, req.ToolURL.Host, req.Conversation)
	if err != nil {
		return err
	}
	defer release()

	call := &ToolCall{
		Params: &sdk.CallToolParams{
			Name:      toolName,
			Arguments: arguments,
		},
		// Empty for anything that did not come from a declared tool list, such as
		// a connection test.
		DefinitionHash: req.ToolURL.Query().Get("h"),
	}

	meta, err := req.Conversation.GetAttachment(ctx, McpGatewayMetadataKey)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("failed to get MCP gateway metadata: %w", err)
		}
	}
	if meta != nil {
		call.Params.Meta, err = metaFromAttachment(meta)
		if err != nil {
			return err
		}
	}

	if async, ok := transport.(asyncTransport); ok {
		resumeToken := serializable.NewMap(
			serializable.ObjectProperty{
				Key:   "conversation_id",
				Value: serializable.VString(req.Conversation.ID()),
			},
			serializable.ObjectProperty{
				Key:   "connection_id",
				Value: serializable.VString(req.ToolURL.Host),
			},
			serializable.ObjectProperty{
				Key:   "token",
				Value: req.Replier.GetResumeToken(),
			},
		)
		return async.callToolAsync(ctx, call, resumeToken)
	}

	result, err := transport.callTool(ctx, call)
	if err != nil {
		return describeToolCallError(err)
	}

	response, err := g.CreateToolCallResponse(ctx, req.ToolURL.Host, result)
	if err != nil {
		return fmt.Errorf("failed to create tool call response: %w", err)
	}
	return req.Replier.Reply(response)
}

// metaFromAttachment renders stored conversation metadata as the _meta object
// carried on each tool call.
func metaFromAttachment(meta serializable.Value) (sdk.Meta, error) {
	raw, err := serializable.AppendJSON(nil, meta)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal MCP gateway metadata: %w", err)
	}
	var out sdk.Meta
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("failed to convert MCP gateway metadata: %w", err)
	}
	return out, nil
}

// describeToolCallError surfaces a protocol error from the server with its code
// and message, which a model can sometimes act on, rather than as an opaque
// transport failure.
func describeToolCallError(err error) error {
	var wire *sdkjsonrpc.Error
	if !errors.As(err, &wire) {
		return fmt.Errorf("failed to call tool: %w", err)
	}

	message := fmt.Sprintf("JSONRPC error [%v]: %s", wire.Code, wire.Message)
	if len(wire.Data) > 0 {
		message = fmt.Sprintf("%s (%s)", message, string(wire.Data))
	}
	return errors.Enhanced(errors.New(message)).WithUserMessage(message)
}

// conversationTransport opens a transport for one operation of a conversation,
// and returns the function that finishes with it.
//
// Nothing here is keyed by the conversation. A poolable connection hands back a
// shared transport, because a transport belongs to the connection rather than to
// whoever is calling over it; anything else gets one of its own.
func (g *Gateway) conversationTransport(ctx context.Context, connectionID string, convo conversation.Conversation) (ConnectionTransport, func(), error) {
	connection, err := g.connectionStore.GetConnection(ctx, connectionID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get connection: %w", err)
	}

	// Conversation tags only, never request tags: they decide which subscriptions
	// a tunnel may be served from, and that is a property of the conversation
	// rather than of one message in it.
	return g.pool.Transport(ctx, connection, &TransportRequest{
		ConversationID: convo.ID(),
		Tags:           tagsFromConversation(convo.Tags()),
	})
}

// tagsFromConversation converts the runtime's tags into the form a subscription's
// criteria are matched against.
func tagsFromConversation(tags []*conversation.Tag) []Tag {
	if len(tags) == 0 {
		return nil
	}
	out := make([]Tag, 0, len(tags))
	for _, t := range tags {
		if t == nil {
			continue
		}
		out = append(out, Tag{Name: t.Name, Value: t.Value})
	}
	return out
}

func openTransport(ctx context.Context, conn Connection, req *TransportRequest) (ConnectionTransport, error) {
	transport, err := conn.newTransport(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to open a transport: %w", err)
	}

	if err := transport.start(ctx); err != nil {
		return nil, fmt.Errorf("failed to start a transport: %w", err)
	}
	return transport, nil
}

// CreateToolCallResponse converts an MCP tool result into the runtime's own
// representation, storing binary payloads as assets.
func (g *Gateway) CreateToolCallResponse(ctx context.Context, connectionID string, result *sdk.CallToolResult) (*externaltool.CallResponse, error) {
	if result == nil {
		return nil, fmt.Errorf("tool returned no result")
	}

	if result.NeedsInput() {
		// The server needs sampling, elicitation or roots to finish the call.
		// This client advertises none of those, so there is nothing to answer
		// with and retrying would loop.
		const message = "the MCP server requested additional input to complete this tool call, which this client does not support"
		return nil, errors.Enhanced(errors.New(message)).WithUserMessage(message)
	}

	outputs := make([]any, 0, len(result.Content))
	for _, content := range result.Content {
		switch block := content.(type) {
		case *sdk.TextContent:
			outputs = append(outputs, serializable.VString(block.Text))

		case *sdk.ImageContent:
			artifact, err := g.storeAsset(ctx, block.Data, block.MIMEType)
			if err != nil {
				return nil, fmt.Errorf("failed to store image asset: %w", err)
			}
			outputs = append(outputs, artifact)

		case *sdk.AudioContent:
			artifact, err := g.storeAsset(ctx, block.Data, block.MIMEType)
			if err != nil {
				return nil, fmt.Errorf("failed to store audio asset: %w", err)
			}
			outputs = append(outputs, artifact)

		case *sdk.ResourceLink:
			// A pointer to a resource the client may fetch separately. Resources
			// are not wired into the gateway, so the link is surfaced as text so
			// the model can still see and cite it.
			outputs = append(outputs, serializable.VString(
				describeResourceLink(block.URI, block.Name, block.Description, block.MIMEType)))

		case *sdk.EmbeddedResource:
			if block.Resource == nil {
				continue
			}
			if block.Resource.MIMEType == artifactMimeType {
				rsc, err := createArtifact(connectionID, block.Resource.URI, block.Resource.Text)
				if err != nil {
					log.Error(ctx, "failed to create artifact from embedded resource content", "error", err)
					return nil, fmt.Errorf("failed to create artifact from embedded resource content: %w", err)
				}
				outputs = append(outputs, rsc)
				continue
			}

			body := block.Resource.Blob
			if body == nil {
				body = []byte(block.Resource.Text)
			}
			artifact, err := g.storeAsset(ctx, body, block.Resource.MIMEType)
			if err != nil {
				return nil, fmt.Errorf("failed to store embedded resource asset: %w", err)
			}
			outputs = append(outputs, artifact)

		default:
			// Unknown block types are dropped rather than left as a hole in the
			// output.
			log.Warn(ctx, "ignoring unsupported MCP content type", "type", fmt.Sprintf("%T", content))
		}
	}

	// Servers returning structured output SHOULD also mirror it into a text
	// block for older clients, but not all of them do.
	if len(outputs) == 0 && result.StructuredContent != nil {
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal structured content: %w", err)
		}
		outputs = append(outputs, serializable.VString(string(raw)))
	}

	return &externaltool.CallResponse{
		Output:  outputs,
		IsError: result.IsError,
	}, nil
}

func (g *Gateway) storeAsset(ctx context.Context, body []byte, contentType string) (any, error) {
	stored, err := g.assetStore.StoreAsset(ctx, &asset.AssetInfo{
		Body:          bytes.NewReader(body),
		ExposeToModel: true,
		Size:          int64(len(body)),
		ContentType:   contentType,
	})
	if err != nil {
		log.Error(ctx, "failed to store asset", "contentType", contentType, "error", err)
		return nil, err
	}
	return asset.NewAssetArtifact(stored, nil), nil
}

func describeResourceLink(uri string, name string, description string, mimeType string) string {
	var sb strings.Builder
	sb.WriteString("resource: ")
	if name != "" {
		sb.WriteString(name)
		sb.WriteString(" <")
		sb.WriteString(uri)
		sb.WriteString(">")
	} else {
		sb.WriteString(uri)
	}
	if mimeType != "" {
		sb.WriteString(" (")
		sb.WriteString(mimeType)
		sb.WriteString(")")
	}
	if description != "" {
		sb.WriteString(": ")
		sb.WriteString(description)
	}
	return sb.String()
}
