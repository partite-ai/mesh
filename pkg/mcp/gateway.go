package mcp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

const McpGatewayMetadataKey = "mcp_gateway_meta"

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

// GetTools lists a connection's tools for configuration, outside any
// conversation. With no conversation there are no tags, so an unconstrained
// subscription is what serves this.
func (g *Gateway) GetTools(ctx context.Context, connectionID string) ([]*ToolDefinition, error) {
	connection, err := g.connectionStore.GetConnection(ctx, connectionID)
	if err != nil {
		return nil, fmt.Errorf("failed to get connection: %w", err)
	}
	prepared, err := g.PrepareExplore(ctx, ExploreTarget{Connection: connection})
	if err != nil {
		return nil, err
	}
	return g.InspectTools(ctx, prepared)
}

// preparedTools is what listing a connection's tools for a conversation needs,
// read when the turn was prepared.
type preparedTools struct {
	gateway  *Gateway
	prepared *preparedConnection
}

// prepareTools reads what listing a connection's tools for a conversation needs:
// the connection, and a tunnel's subscriptions. It only reads.
func (g *Gateway) prepareTools(ctx context.Context, connectionID string, convo conversation.Conversation) (*preparedTools, error) {
	prepared, err := g.prepareConnection(ctx, connectionID, convo)
	if err != nil {
		return nil, err
	}
	return &preparedTools{gateway: g, prepared: prepared}, nil
}

// fetch lists the tools. It opens a transport, so it runs with no transaction
// open.
func (p *preparedTools) fetch(ctx context.Context) ([]*ToolDefinition, error) {
	transport, release, err := p.gateway.pool.transport(ctx, p.prepared.connection, p.prepared.request)
	if err != nil {
		return nil, err
	}
	defer release()
	return transport.getTools(ctx)
}

// preparedConnection is a connection, with what opening a transport for one
// conversation needs.
type preparedConnection struct {
	id         string
	connection Connection
	request    *transportRequest
}

// prepareConnection reads a connection, and a tunnel's subscriptions, so a
// transport can be opened later with no transaction open.
func (g *Gateway) prepareConnection(ctx context.Context, connectionID string, convo conversation.Conversation) (*preparedConnection, error) {
	connection, err := g.connectionStore.GetConnection(ctx, connectionID)
	if err != nil {
		return nil, fmt.Errorf("failed to get connection: %w", err)
	}

	// Conversation tags only, never request tags: they decide which subscriptions
	// a tunnel may be served from, and that is a property of the conversation
	// rather than of one message in it.
	request, err := newTransportRequest(ctx, connection, convo.ID(), tagsFromConversation(convo.Tags()))
	if err != nil {
		return nil, err
	}
	return &preparedConnection{id: connectionID, connection: connection, request: request}, nil
}

// ResumeToolRequest makes a queued call's reply its result.
func (g *Gateway) ResumeToolRequest(_ context.Context, resume *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return &queuedReplyRequest{gateway: g, connectionID: resume.ToolURL.Host, reply: resume.Response}, nil
}

func (g *Gateway) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	input := req.Input
	if parameters := resourceParametersFromURL(req.ToolURL); len(parameters) > 0 && input != nil {
		var err error
		if input, err = resolveResourceArguments(ctx, req.Conversation, parameters, input); err != nil {
			return nil, err
		}
	}
	argJSON, err := serializable.AppendRawJSON(nil, input)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal arguments: %w", err)
	}

	var toolName string
	var arguments any

	switch req.ToolURL.Scheme {
	case "mcp":
		toolName = strings.TrimPrefix(req.ToolURL.EscapedPath(), "/")
		toolName, err = url.PathUnescape(toolName)
		if err != nil {
			return nil, fmt.Errorf("failed to unescape tool name: %w", err)
		}
		arguments = json.RawMessage(argJSON)
	default:
		return nil, fmt.Errorf("unsupported tool URL scheme: %s", req.ToolURL.Scheme)
	}

	prepared, err := g.prepareConnection(ctx, req.ToolURL.Host, req.Conversation)
	if err != nil {
		return nil, err
	}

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
			return nil, fmt.Errorf("failed to get MCP gateway metadata: %w", err)
		}
	}
	if meta != nil {
		call.Params.Meta, err = metaFromAttachment(meta)
		if err != nil {
			return nil, err
		}
	}

	return &toolCallRequest{gateway: g, prepared: prepared, call: call}, nil
}

// toolCallRequest is one call to an MCP tool. A transport that queues the call
// writes it to the queue when the call commits, and the call waits for the
// reply; any other transport makes the call before it commits.
type toolCallRequest struct {
	gateway  *Gateway
	prepared *preparedConnection
	call     *ToolCall

	async   asyncTransport
	release func()
	result  *sdk.CallToolResult
}

func (r *toolCallRequest) Perform(ctx context.Context) error {
	transport, release, err := r.gateway.pool.transport(ctx, r.prepared.connection, r.prepared.request)
	if err != nil {
		return err
	}
	if async, ok := transport.(asyncTransport); ok {
		r.async = async
		r.release = release
		return nil
	}
	defer release()

	result, err := transport.callTool(ctx, r.call)
	if err != nil {
		return describeToolCallError(err)
	}
	if err := checkToolCallResult(result); err != nil {
		return err
	}
	r.result = result
	return nil
}

func (r *toolCallRequest) Commit(ctx context.Context, _ conversation.Request, suspend externaltool.Suspend) (externaltool.ToolCallResult, error) {
	if r.async != nil {
		defer r.release()
		token, result := suspend(replyWaitName, nil)
		key := resumeTokenFor(r.prepared.request.conversationID, r.prepared.id, token)
		if err := r.async.callToolAsync(ctx, r.call, key); err != nil {
			return nil, err
		}
		return result, nil
	}

	response, err := r.gateway.CreateToolCallResponse(ctx, r.prepared.id, r.result)
	if err != nil {
		return nil, fmt.Errorf("failed to create tool call response: %w", err)
	}
	return externaltool.ToolCallResultOf(response), nil
}

// metaFromAttachment renders stored conversation metadata as the _meta object
// carried on each tool call.
func metaFromAttachment(meta serializable.Value) (sdk.Meta, error) {
	raw, err := serializable.AppendRawJSON(nil, meta)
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
	var notAuthorized *authorizationError
	if errors.As(err, &notAuthorized) {
		return notAuthorized
	}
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

func openTransport(ctx context.Context, conn Connection, req *transportRequest) (ConnectionTransport, error) {
	transport, err := conn.newTransport(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to open a transport: %w", err)
	}

	if err := transport.start(ctx); err != nil {
		return nil, fmt.Errorf("failed to start a transport: %w", err)
	}
	return transport, nil
}

// checkToolCallResult refuses a result the runtime cannot take: one that needs
// the server to be answered first.
func checkToolCallResult(result *sdk.CallToolResult) error {
	if result.NeedsInput() {
		// The server needs sampling, elicitation or roots to finish the call.
		// This client advertises none of those, so there is nothing to answer
		// with and retrying would loop.
		const message = "the MCP server requested additional input to complete this tool call, which this client does not support"
		return errors.Enhanced(errors.New(message)).WithUserMessage(message)
	}
	return nil
}

// CreateToolCallResponse converts an MCP tool result into the runtime's own
// representation, storing binary payloads as assets.
func (g *Gateway) CreateToolCallResponse(ctx context.Context, connectionID string, result *sdk.CallToolResult) (*externaltool.CallResponse, error) {
	if result == nil {
		return nil, fmt.Errorf("tool returned no result")
	}

	if err := checkToolCallResult(result); err != nil {
		return nil, err
	}

	outputs := make([]any, 0, len(result.Content))
	for _, content := range result.Content {
		switch block := content.(type) {
		case *sdk.TextContent:
			outputs = append(outputs, serializable.VString(block.Text))

		case *sdk.ImageContent:
			stored, err := g.storeAsset(ctx, block.Data, block.MIMEType)
			if err != nil {
				return nil, fmt.Errorf("failed to store image asset: %w", err)
			}
			outputs = append(outputs, resource.NewToolMedia(stored, connectionID, annotationsExcludeAssistant(block.Annotations)))

		case *sdk.AudioContent:
			stored, err := g.storeAsset(ctx, block.Data, block.MIMEType)
			if err != nil {
				return nil, fmt.Errorf("failed to store audio asset: %w", err)
			}
			outputs = append(outputs, resource.NewToolMedia(stored, connectionID, annotationsExcludeAssistant(block.Annotations)))

		case *sdk.ResourceLink:
			// A resource to act on later. Nothing is read now: the agent reads
			// it with read_resource if it wants to.
			size := optional.Uninitialized[int64]()
			if block.Size != nil {
				size = optional.Of(*block.Size)
			}
			outputs = append(outputs, resource.NewLink(connectionID, block.URI, block.Name, block.Description, block.MIMEType, size, metaValue(block.Meta), annotationsExcludeAssistant(block.Annotations)))

		case *sdk.EmbeddedResource:
			if block.Resource == nil {
				continue
			}
			embedded, err := g.embeddedResource(ctx, connectionID, block.Resource, block.Annotations)
			if err != nil {
				return nil, err
			}
			outputs = append(outputs, embedded)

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

// embeddedResource is a server resource that came with its contents. The
// contents, text or bytes, are stored once as an asset, so no checkpoint holds
// a copy of them.
func (g *Gateway) embeddedResource(ctx context.Context, connectionID string, contents *sdk.ResourceContents, annotations *sdk.Annotations) (*resource.Embedded, error) {
	data, mediaType := contents.Blob, contents.MIMEType
	if data == nil {
		data = []byte(contents.Text)
		if mediaType == "" {
			mediaType = "text/plain"
		}
	}
	stored, err := g.storeAsset(ctx, data, mediaType)
	if err != nil {
		return nil, fmt.Errorf("failed to store embedded resource asset: %w", err)
	}
	var lastModified optional.Optional[time.Time]
	if annotations != nil && annotations.LastModified != "" {
		if at, err := time.Parse(time.RFC3339, annotations.LastModified); err == nil {
			lastModified = optional.Of(at)
		}
	}
	// An embedded resource comes with no name, so it is named by the last segment
	// of its URI's path, such as main.rs.
	var name string
	if u, err := url.Parse(contents.URI); err == nil && u.Path != "" && !strings.HasSuffix(u.Path, "/") {
		name = path.Base(u.Path)
	}
	return resource.NewEmbedded(stored, connectionID, contents.URI, name, metaValue(contents.Meta), lastModified, annotationsExcludeAssistant(annotations)), nil
}

// annotationsExcludeAssistant reports whether annotations give an audience
// without the assistant, so the content is for the user alone.
func annotationsExcludeAssistant(annotations *sdk.Annotations) bool {
	return annotations != nil && len(annotations.Audience) > 0 && !slices.Contains(annotations.Audience, sdk.Role("assistant"))
}

func (g *Gateway) storeAsset(ctx context.Context, body []byte, contentType string) (asset.Asset, error) {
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
	return stored, nil
}

// metaValue reads a resource's _meta into a value. A map has no order, so its
// keys are sorted.
func metaValue(meta sdk.Meta) serializable.VMap {
	if len(meta) == 0 {
		return nil
	}
	value, err := serializable.ReadRawDeserializedJSON(map[string]any(meta))
	if err != nil {
		return nil
	}
	m, _ := value.(serializable.VMap)
	return m
}
