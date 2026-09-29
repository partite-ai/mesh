package mcp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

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
	sessionCache    SessionCache
	assetStore      asset.AssetStore
}

func NewGateway(
	connectionStore ConnectionStore,
	sessionCache SessionCache,
	assetStore asset.AssetStore,
) *Gateway {
	return &Gateway{
		connectionStore: connectionStore,
		sessionCache:    sessionCache,
		assetStore:      assetStore,
	}
}

func (g *Gateway) GetTools(ctx context.Context, connectionID string, convo conversation.Conversation) ([]*ToolDefinition, error) {
	if convo == nil {
		connection, err := g.connectionStore.GetConnection(ctx, connectionID)
		if err != nil {
			return nil, fmt.Errorf("failed to get connection: %w", err)
		}

		session, err := createNewSession(ctx, connection)
		if err != nil {
			return nil, fmt.Errorf("failed to create new session: %w", err)
		}
		defer func() {
			timeoutCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			go session.destroy(timeoutCtx)
		}()

		return session.getTools(ctx)
	}

	session, err := g.resolveConversationSession(ctx, connectionID, convo.ID())
	if err != nil {
		return nil, err
	}

	return session.getTools(ctx)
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

	session, err := g.resolveConversationSession(ctx, req.ToolURL.Host, req.Conversation.ID())
	if err != nil {
		return err
	}

	params := &sdk.CallToolParams{
		Name:      toolName,
		Arguments: arguments,
	}

	meta, err := req.Conversation.GetAttachment(ctx, McpGatewayMetadataKey)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("failed to get MCP gateway metadata: %w", err)
		}
	}
	if meta != nil {
		params.Meta, err = metaFromAttachment(meta)
		if err != nil {
			return err
		}
	}

	if async, ok := session.(asyncSession); ok {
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
		return async.callToolAsync(ctx, params, resumeToken)
	}

	result, err := session.callTool(ctx, params)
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

func (g *Gateway) resolveConversationSession(ctx context.Context, connectionID string, convoID string) (ConnectionSession, error) {
	session, err := g.sessionCache.GetConversationSession(ctx, connectionID, convoID)
	if err != nil {
		return nil, fmt.Errorf("failed to get conversation session: %w", err)
	}

	if session != nil {
		return session, nil
	}

	connection, err := g.connectionStore.GetConnection(ctx, connectionID)
	if err != nil {
		return nil, fmt.Errorf("failed to get connection: %w", err)
	}

	session, err = createNewSession(ctx, connection)
	if err != nil {
		return nil, fmt.Errorf("failed to create new session: %w", err)
	}

	err = g.sessionCache.SetConversationSession(ctx, connectionID, convoID, session)
	if err != nil {
		return nil, fmt.Errorf("failed to cache conversation session: %w", err)
	}
	return session, nil
}

func createNewSession(ctx context.Context, conn Connection) (ConnectionSession, error) {
	session, err := conn.createSession(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create session: %w", err)
	}

	if err := session.start(ctx); err != nil {
		return nil, fmt.Errorf("failed to start session: %w", err)
	}
	return session, nil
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
