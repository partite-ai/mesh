package mcp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

const McpGatewayMetadataKey = "mcp_gateway_meta"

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
	var toolName string
	var args any

	argJSON, err := serializable.AppendJSON(nil, req.Input)
	if err != nil {
		return fmt.Errorf("failed to marshal arguments: %w", err)
	}

	switch req.ToolURL.Scheme {
	case "mcp-artifact":
		toolName = "invoke_partite_artifact_operation"
		artifactURI := strings.TrimPrefix(req.ToolURL.EscapedPath(), "/")
		artifactURI, err = url.PathUnescape(artifactURI)
		if err != nil {
			return fmt.Errorf("failed to unescape artifact URI: %w", err)
		}
		args = map[string]any{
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
		args = json.RawMessage(argJSON)
	default:
		return fmt.Errorf("unsupported tool URL scheme: %s", req.ToolURL.Scheme)
	}
	session, err := g.resolveConversationSession(ctx, req.ToolURL.Host, req.Conversation.ID())
	if err != nil {
		return err
	}

	meta, err := req.Conversation.GetAttachment(ctx, McpGatewayMetadataKey)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("failed to get MCP gateway metadata: %w", err)
		}
	}

	params := map[string]any{
		"name":      toolName,
		"arguments": args,
	}

	if meta != nil {
		params["_meta"] = serializable.JsonMarshaller{Value: meta}
	}

	request := jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  "tools/call",
		ID:      generateRequestID(),
		Params:  params,
	}

	if as, ok := session.(asyncSession); ok {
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
		return as.sendRequestAsync(ctx, &request, resumeToken)
	} else {
		response, err := session.sendRequest(ctx, &request)
		if err != nil {
			return fmt.Errorf("failed to call tool: %w", err)
		}
		if response.Error != nil {
			var errorData any
			if errorSeri, err := json.Marshal(response.Error.Data); err != nil {
				errorData = response.Error.Data
			} else {
				errorData = string(errorSeri)
			}

			errorString := fmt.Sprintf("JSONRRC error [%v]: %s (%v)", response.Error.Code, response.Error.Message, errorData)
			return errors.Enhanced(
				errors.New(errorString),
			).WithUserMessage(errorString)
		}

		tcr, err := g.CreateToolCallResponse(ctx, req.ToolURL.Host, response.Result)
		if err != nil {
			return fmt.Errorf("failed to create tool call response: %w", err)
		}
		return req.Replier.Reply(tcr)
	}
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

	sendInitialization := func() (*JSONRPCResponse, error) {
		err := session.start(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to start session: %w", err)
		}

		request := createInitializeRequest(generateRequestID())
		return session.sendRequest(ctx, request)
	}

	response, err := sendInitialization()

	if err != nil {
		// Backwards compatibility for legacy HTTP connections
		if httpSession, ok := session.(*streamableHTTPSession); ok {
			var statusErr *responseStatusError
			if errors.As(err, &statusErr) && (statusErr.StatusCode() == http.StatusNotFound || statusErr.StatusCode() == http.StatusMethodNotAllowed) {
				legacySession := newLegacySSESession(
					httpSession.url,
					httpSession.client,
				)
				session = legacySession
				response, err = sendInitialization()
			}
		}
	}

	if err != nil {
		return nil, fmt.Errorf("failed to initialize session: %w", err)
	}

	if response.Error != nil {
		log.Error(ctx, "failed to initialize session", "error", response.Error, "code", response.Error.Code, "data", response.Error.Data)
		return nil, fmt.Errorf("failed to initialize session: %s", response.Error.Message)
	}

	var initResponse initResponseResult

	if err := json.Unmarshal(response.Result, &initResponse); err != nil {
		return nil, fmt.Errorf("failed to unmarshal initialize response: %w", err)
	}

	versionSupported := slices.Contains(supportedMcpVersions, initResponse.ProtocolVersion)

	if !versionSupported {
		return nil, fmt.Errorf("unsupported protocol version: %s", initResponse.ProtocolVersion)
	}

	if initResponse.Capabilities.Tools == nil {
		return nil, fmt.Errorf("server does not support tools")
	}

	err = session.sendNotification(ctx, &jsonRPCNotification{
		JSONRPC: "2.0",
		Method:  "notifications/initialized",
	})
	if err != nil {
		return nil, fmt.Errorf("failed to send initialized notification: %w", err)
	}

	return session, nil
}

func (g *Gateway) CreateToolCallResponse(ctx context.Context, connectionID string, rawToolResponse json.RawMessage) (*externaltool.CallResponse, error) {
	var toolResponse struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			MimeType string `json:"mimeType"`
			Resource struct {
				URI      string `json:"uri"`
				MimeType string `json:"mimeType"`
				Text     string `json:"text"`
				Blob     string `json:"blob"`
			}
		} `json:"content"`
		IsError bool `json:"isError"`
	}

	if err := json.Unmarshal(rawToolResponse, &toolResponse); err != nil {
		return nil, fmt.Errorf("failed to unmarshal tool response: %w", err)
	}

	outputs := make([]any, len(toolResponse.Content))
	for i, item := range toolResponse.Content {
		switch item.Type {
		case "text":
			outputs[i] = serializable.VString(item.Text)
		case "audio":
			data, err := base64.StdEncoding.DecodeString(item.Data)
			if err != nil {
				return nil, fmt.Errorf("failed to decode audio data: %w", err)
			}
			// Create asset from audio data
			ast, err := g.assetStore.StoreAsset(ctx, &asset.AssetInfo{
				Body:          bytes.NewReader(data),
				ExposeToModel: true,
				Size:          int64(len(data)),
				ContentType:   item.MimeType,
			})
			if err != nil {
				log.Error(ctx, "failed to store audio asset", "error", err)
				return nil, fmt.Errorf("failed to store audio asset: %w", err)
			}

			outputs[i] = asset.NewAssetArtifact(ast, nil)
		case "image":
			data, err := base64.StdEncoding.DecodeString(item.Data)
			if err != nil {
				return nil, fmt.Errorf("failed to decode image data: %w", err)
			}

			// Create asset from image data
			ast, err := g.assetStore.StoreAsset(ctx, &asset.AssetInfo{
				Body:          bytes.NewReader(data),
				ExposeToModel: true,
				Size:          int64(len(data)),
				ContentType:   item.MimeType,
			})
			if err != nil {
				log.Error(ctx, "failed to store image asset", "error", err)
				return nil, fmt.Errorf("failed to store image asset: %w", err)
			}

			outputs[i] = asset.NewAssetArtifact(ast, nil)
		case "resource":
			var data []byte
			if item.Resource.Blob != "" {
				d, err := base64.StdEncoding.DecodeString(item.Resource.Blob)
				if err != nil {
					return nil, fmt.Errorf("failed to decode resource blob: %w", err)
				}
				data = d
			}
			switch item.Resource.MimeType {
			case "application/x-partite-artifact":
				rsc, err := createArtifact(connectionID, item.Resource.URI, item.Resource.Text)
				if err != nil {
					log.Error(ctx, "failed to create artifact from embedded resource content", "error", err)
					return nil, fmt.Errorf("failed to create artifact from embedded resource content: %w", err)
				}
				outputs[i] = rsc
			default:
				assetContent := data
				if assetContent == nil {
					assetContent = []byte(item.Resource.Text)
				}
				ast, err := g.assetStore.StoreAsset(ctx, &asset.AssetInfo{
					Body:          bytes.NewReader(assetContent),
					ContentType:   item.Resource.MimeType,
					ExposeToModel: true,
					Size:          int64(len(assetContent)),
				})
				if err != nil {
					log.Error(ctx, "failed to store embedded resource asset", "error", err)
					return nil, fmt.Errorf("failed to store embedded resource asset: %w", err)
				}

				outputs[i] = asset.NewAssetArtifact(ast, nil)
			}
		}
	}
	return &externaltool.CallResponse{
		Output:  outputs,
		IsError: toolResponse.IsError,
	}, nil
}

func createInitializeRequest(requestID string) *jsonRPCRequest {
	request := jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  "initialize",
		ID:      requestID,
		Params: map[string]any{
			"protocolVersion": latestSupportedMcpVersion,
			"capabilities":    map[string]any{},
			"clientInfo": map[string]any{
				"name":    "PartiteMesh",
				"version": "1.0",
			},
		},
	}
	return &request
}

func createToolDefinitions(rawTools *listToolsResult) []*ToolDefinition {
	tools := make([]*ToolDefinition, 0, len(rawTools.Tools))
	for _, rawTool := range rawTools.Tools {
		if rawTool.Name == "invoke_partite_artifact_operation" {
			// Skip the MCP artifact operation tool, as it should not be exposed to the model directly
			// This tool is used internally to handle MCP artifact operations.
			continue
		}
		tools = append(tools, &ToolDefinition{
			Name:        rawTool.Name,
			Description: rawTool.Description,
			InputSchema: rawTool.InputSchema,
			Annotations: rawTool.Annotations,
		})
	}
	return tools
}
