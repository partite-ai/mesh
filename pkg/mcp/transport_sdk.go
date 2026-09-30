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

// sdkTransport adapts a go-sdk client session to ConnectionTransport. The SDK
// negotiates the protocol version, so it speaks 2026-07-28 to servers that
// support it and falls back to the initialize handshake otherwise.
type sdkTransport struct {
	toolCache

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

var _ ConnectionTransport = (*sdkTransport)(nil)

func newSDKTransport(transport sdk.Transport, describeStartError func(error) error) *sdkTransport {
	t := &sdkTransport{
		transport:          transport,
		describeStartError: describeStartError,
	}
	t.client = sdk.NewClient(
		&sdk.Implementation{Name: clientName, Version: clientVersion},
		&sdk.ClientOptions{
			ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {
				t.resetTools()
			},
		},
	)
	return t
}

// start connects to the server, performing whichever handshake the negotiated
// protocol version requires.
func (s *sdkTransport) start(ctx context.Context) error {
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
func (s *sdkTransport) alive() bool {
	if s.dead.Load() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session != nil && !s.closed
}

func (s *sdkTransport) current() (*sdk.ClientSession, error) {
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

func (s *sdkTransport) getTools(ctx context.Context) ([]*ToolDefinition, error) {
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

func (s *sdkTransport) callTool(ctx context.Context, call *ToolCall) (*sdk.CallToolResult, error) {
	session, err := s.current()
	if err != nil {
		return nil, err
	}
	if err := s.checkDefinition(ctx, call); err != nil {
		return nil, err
	}
	return session.CallTool(ctx, call.Params)
}

// checkDefinition refuses a call whose definition the server no longer offers.
//
// There is one peer here and it is connected, so the question is answerable now.
// The model answers in the shape of the definition it was shown, and a server
// that has changed its schema since would be handed arguments built for the old
// one — so it is better to say so and let the model retry against the list it is
// shown next, than to call with arguments the tool cannot read.
func (s *sdkTransport) checkDefinition(ctx context.Context, call *ToolCall) error {
	if call.DefinitionHash == "" {
		return nil
	}
	tools, err := s.getTools(ctx)
	if err != nil {
		// The call is the authority on whether it works; a list that cannot be
		// read is no reason to refuse it.
		return nil
	}
	for _, tool := range tools {
		if tool.Name == call.Params.Name && tool.Hash() == call.DefinitionHash {
			return nil
		}
	}
	return &ErrToolDefinitionChanged{Tool: call.Params.Name}
}

func (s *sdkTransport) close(ctx context.Context) error {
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

	if inputSchema == nil {
		// Normalised here, at the one place a definition is built, so that a tool
		// declaring no schema hashes the same wherever it is read. A tool call is
		// routed by that hash, and two spellings of "no arguments" would route to
		// nothing.
		inputSchema = map[string]any{"type": "object"}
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
