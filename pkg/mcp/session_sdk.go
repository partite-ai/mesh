package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/log"
)

// sdkSession adapts a go-sdk client session to ConnectionSession. The SDK
// negotiates the protocol version, so a session speaks 2026-07-28 to servers
// that support it and falls back to the initialize handshake otherwise. Both the
// Streamable HTTP and stdio transports are built on this.
type sdkSession struct {
	baseSession

	client    *sdk.Client
	transport sdk.Transport

	// describeStartError lets a transport add context to a failed handshake.
	describeStartError func(error) error

	mu      sync.Mutex
	session *sdk.ClientSession
	closed  bool

	// dead is set once the peer closes the connection.
	dead atomic.Bool
}

var _ ConnectionSession = (*sdkSession)(nil)

func newSDKSession(transport sdk.Transport, describeStartError func(error) error) *sdkSession {
	session := &sdkSession{
		transport:          transport,
		describeStartError: describeStartError,
	}
	session.client = sdk.NewClient(
		&sdk.Implementation{Name: clientName, Version: clientVersion},
		&sdk.ClientOptions{
			ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {
				session.resetTools()
			},
		},
	)
	return session
}

// start connects to the server, performing whichever handshake the negotiated
// protocol version requires.
func (s *sdkSession) start(ctx context.Context) error {
	session, err := s.client.Connect(ctx, s.transport, nil)
	if err != nil {
		if s.describeStartError != nil {
			return s.describeStartError(err)
		}
		return err
	}

	if result := session.InitializeResult(); result != nil && result.Capabilities != nil && result.Capabilities.Tools == nil {
		session.Close()
		return fmt.Errorf("server does not support tools")
	}

	negotiated := ""
	if result := session.InitializeResult(); result != nil {
		negotiated = result.ProtocolVersion
	}
	// The negotiated revision decides whether this session is stateless or
	// carries a handshake and a session id, so it is worth recording once.
	log.Debug(ctx, "MCP session established",
		"protocolVersion", negotiated,
		"hasServerSessionID", session.ID() != "",
	)

	s.mu.Lock()
	s.session = session
	s.mu.Unlock()

	go func() {
		// Wait returns once the connection is finished, whether the peer went
		// away or we closed it ourselves.
		_ = session.Wait()
		s.dead.Store(true)
	}()

	return nil
}

// alive reports whether the session is still usable.
func (s *sdkSession) alive() bool {
	if s.dead.Load() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session != nil && !s.closed
}

func (s *sdkSession) current() (*sdk.ClientSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, fmt.Errorf("session is closed")
	}
	if s.session == nil {
		return nil, fmt.Errorf("session has not been started")
	}
	return s.session, nil
}

func (s *sdkSession) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return s.getToolsVia(ctx, func(ctx context.Context) ([]*ToolDefinition, error) {
		session, err := s.current()
		if err != nil {
			return nil, err
		}

		var tools []*ToolDefinition
		// The iterator follows nextCursor, so a server that pages its tool list
		// is read in full.
		for tool, err := range session.Tools(ctx, nil) {
			if err != nil {
				return nil, fmt.Errorf("failed to list tools: %w", err)
			}
			definition, err := toolDefinitionFromSDK(tool)
			if err != nil {
				return nil, err
			}
			if definition == nil {
				continue
			}
			tools = append(tools, definition)
		}
		return tools, nil
	})
}

func (s *sdkSession) callTool(ctx context.Context, params *sdk.CallToolParams) (*sdk.CallToolResult, error) {
	session, err := s.current()
	if err != nil {
		return nil, err
	}
	return session.CallTool(ctx, params)
}

func (s *sdkSession) destroy(ctx context.Context) error {
	s.mu.Lock()
	session := s.session
	s.closed = true
	s.mu.Unlock()

	if session == nil {
		return nil
	}
	return session.Close()
}

func toolDefinitionFromSDK(tool *sdk.Tool) (*ToolDefinition, error) {
	if tool.Name == toolNameInvokeArtifactOperation {
		// Handled internally for MCP artifacts, never offered to the model.
		return nil, nil
	}

	inputSchema, err := schemaAsMap(tool.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to read input schema for tool %s: %w", tool.Name, err)
	}
	outputSchema, err := schemaAsMap(tool.OutputSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to read output schema for tool %s: %w", tool.Name, err)
	}

	definition := &ToolDefinition{
		Name:         tool.Name,
		Title:        tool.Title,
		Description:  tool.Description,
		InputSchema:  inputSchema,
		OutputSchema: outputSchema,
	}
	if tool.Annotations != nil {
		definition.Annotations = ToolAnnotation{
			Title:           tool.Annotations.Title,
			ReadOnlyHint:    tool.Annotations.ReadOnlyHint,
			DestructiveHint: tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint,
			IdempotentHint:  tool.Annotations.IdempotentHint,
			OpenWorldHint:   tool.Annotations.OpenWorldHint != nil && *tool.Annotations.OpenWorldHint,
		}
	}
	return definition, nil
}

// schemaAsMap renders a tool schema as a plain JSON object, which is what
// messagetype.MessageTypeFromJSONSchema consumes.
func schemaAsMap(schema any) (map[string]any, error) {
	if schema == nil {
		return nil, nil
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
