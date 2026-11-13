package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/partite-ai/mcp-lite/client"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
)

// sessionTransport adapts an mcp-lite client session to ConnectionTransport.
// The session negotiates the protocol version, so it speaks 2026-07-28 to
// servers that support it and falls back to the initialize handshake
// otherwise. Unlike the SDK's own client, it keeps each tool's schema as the
// server wrote it.
type sessionTransport struct {
	toolCache

	transport sdk.Transport

	// describeStartError lets a transport add context to a failed handshake.
	describeStartError func(error) error

	mu      sync.Mutex
	session *client.Session
	closed  bool

	// restarting holds one slot, taken while a new session is started, so
	// calls that find the session gone together start one between them. A
	// call waiting for the slot gives up when its own context ends.
	restarting chan struct{}

	// dead is set once the peer closes the connection of the current session.
	dead atomic.Bool
}

var _ ConnectionTransport = (*sessionTransport)(nil)

func newSessionTransport(transport sdk.Transport, describeStartError func(error) error) *sessionTransport {
	return &sessionTransport{
		transport:          transport,
		describeStartError: describeStartError,
		restarting:         make(chan struct{}, 1),
	}
}

// start connects to the server, performing whichever handshake the negotiated
// protocol version requires.
func (s *sessionTransport) start(ctx context.Context) error {
	session, err := client.Connect(ctx, s.transport, &client.Options{
		ClientInfo:      &sdk.Implementation{Name: clientName, Version: clientVersion},
		ToolListChanged: s.resetTools,
	})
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
	if s.closed {
		// The transport was closed while the session was being started.
		s.mu.Unlock()
		session.Close()
		return fmt.Errorf("session is closed")
	}
	s.session = session
	s.dead.Store(false)
	s.mu.Unlock()

	go func() {
		// Wait returns once the connection is finished, whether the peer closed
		// it or we did. A session that was replaced does not make the transport
		// dead.
		_ = session.Wait()
		s.mu.Lock()
		if s.session == session {
			s.dead.Store(true)
		}
		s.mu.Unlock()
	}()

	return nil
}

// sessionCall runs call on the transport's session. A server that answers that
// it no longer knows the session, as one that restarted does, has acted on
// nothing, so a new session is started and call runs once more on it.
func sessionCall[T any](ctx context.Context, s *sessionTransport, call func(session *client.Session) (T, error)) (T, error) {
	var zero T
	session, err := s.current()
	if err != nil {
		return zero, err
	}
	result, err := call(session)
	if !errors.Is(err, sdk.ErrSessionMissing) {
		return result, err
	}
	log.Info(ctx, "the MCP server no longer knows the session; starting a new one", "error", err)
	if session, err = s.restart(ctx, session); err != nil {
		return zero, err
	}
	return call(session)
}

// restart replaces gone, a session the server no longer knows, with a new
// session, unless another call already replaced it.
func (s *sessionTransport) restart(ctx context.Context, gone *client.Session) (*client.Session, error) {
	select {
	case s.restarting <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.restarting }()
	s.mu.Lock()
	closed, replaced := s.closed, s.session != gone
	s.mu.Unlock()
	if closed {
		return nil, fmt.Errorf("session is closed")
	}
	if !replaced {
		_ = gone.Close()
		if err := s.start(ctx); err != nil {
			return nil, err
		}
	}
	return s.current()
}

// alive reports whether the session is still usable.
func (s *sessionTransport) alive() bool {
	if s.dead.Load() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session != nil && !s.closed
}

func (s *sessionTransport) current() (*client.Session, error) {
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

func (s *sessionTransport) getTools(ctx context.Context) ([]*ToolDefinition, error) {
	return s.getToolsVia(ctx, func(ctx context.Context) ([]*ToolDefinition, error) {
		return sessionCall(ctx, s, func(session *client.Session) ([]*ToolDefinition, error) {
			var tools []*ToolDefinition
			var check externaltool.ToolListCheck
			// The iterator follows nextCursor, so a server that pages its tool
			// list is read in full, and stopped once the list is over a limit.
			for tool, err := range session.Tools(ctx, nil) {
				if err != nil {
					return nil, fmt.Errorf("failed to list tools: %w", err)
				}
				definition, err := toolDefinitionFromMCP(tool)
				if err != nil {
					return nil, err
				}
				if err := check.Add(definition.Name, definition.size()); err != nil {
					return nil, fmt.Errorf("failed to list tools: %w", err)
				}
				tools = append(tools, definition)
			}
			return tools, nil
		})
	})
}

func (s *sessionTransport) callTool(ctx context.Context, call *ToolCall) (*sdk.CallToolResult, error) {
	if err := s.checkDefinition(ctx, call); err != nil {
		return nil, err
	}
	return sessionCall(ctx, s, func(session *client.Session) (*sdk.CallToolResult, error) {
		return session.CallTool(ctx, call.Params)
	})
}

// checkDefinition refuses a call whose definition the server no longer offers.
//
// There is one peer here and it is connected, so the question is answerable now.
// The model answers in the shape of the definition it was shown, and a server
// that has changed its schema since would be handed arguments built for the old
// one — so it is better to say so and let the model retry against the list it is
// shown next, than to call with arguments the tool cannot read.
func (s *sessionTransport) checkDefinition(ctx context.Context, call *ToolCall) error {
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

func (s *sessionTransport) readResource(ctx context.Context, uri string) (*sdk.ReadResourceResult, error) {
	return sessionCall(ctx, s, func(session *client.Session) (*sdk.ReadResourceResult, error) {
		return session.ReadResource(ctx, &sdk.ReadResourceParams{URI: uri})
	})
}

func (s *sessionTransport) close(ctx context.Context) error {
	s.mu.Lock()
	session := s.session
	s.closed = true
	s.mu.Unlock()

	if session == nil {
		return nil
	}
	return session.Close()
}

// toolDefinitionFromMCP turns a tool an MCP server offers into a definition,
// keeping its schemas as the server wrote them.
func toolDefinitionFromMCP(tool *sdk.Tool) (*ToolDefinition, error) {
	inputSchema, err := schemaBytes(tool.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to read input schema for tool %s: %w", tool.Name, err)
	}
	outputSchema, err := schemaBytes(tool.OutputSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to read output schema for tool %s: %w", tool.Name, err)
	}

	if inputSchema == nil {
		// Normalised here, at the one place a definition is built, so that a tool
		// declaring no schema hashes the same wherever it is read. A tool call is
		// routed by that hash, and two spellings of "no arguments" would route to
		// nothing.
		inputSchema = json.RawMessage(`{"type":"object"}`)
	}

	resourceParameters, err := resourceParametersOf(tool, inputSchema)
	if err != nil {
		return nil, fmt.Errorf("tool %s: %w", tool.Name, err)
	}

	definition := &ToolDefinition{
		Name:               tool.Name,
		Title:              tool.Title,
		Description:        tool.Description,
		InputSchema:        inputSchema,
		OutputSchema:       outputSchema,
		ResourceParameters: resourceParameters,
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

// schemaBytes returns a tool schema as JSON bytes. A schema read by mcp-lite
// is already the server's bytes, which marshal as they are. It must be a JSON
// object, and is nil when the tool has none.
func schemaBytes(schema any) (json.RawMessage, error) {
	if schema == nil {
		return nil, nil
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	if string(raw) == "null" {
		return nil, nil
	}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fmt.Errorf("the schema is not a JSON object")
	}
	return raw, nil
}

// decodeTool reads a tool from JSON with the SDK's type, keeping its schemas
// as the bytes that were sent. Read on its own, the SDK's type would hold a
// schema as a map[string]any, which loses the order of its keys. encoding/json
// decodes into a pointer an interface already holds, so the schemas land in
// the two json.RawMessage values instead.
func decodeTool(raw json.RawMessage) (*sdk.Tool, error) {
	var inputSchema, outputSchema json.RawMessage
	tool := sdk.Tool{InputSchema: &inputSchema, OutputSchema: &outputSchema}
	if err := json.Unmarshal(raw, &tool); err != nil {
		return nil, err
	}
	tool.InputSchema = nil
	if len(inputSchema) > 0 {
		tool.InputSchema = inputSchema
	}
	tool.OutputSchema = nil
	if len(outputSchema) > 0 {
		tool.OutputSchema = outputSchema
	}
	return &tool, nil
}
