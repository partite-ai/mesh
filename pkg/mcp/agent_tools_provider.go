package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/partite-ai/mesh/pkg/boundary"

	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type AgentToolsProvider struct {
	connections []ConnectionToolSelector
	gateway     *Gateway
	// connectionNames are the connections' names, by ID, as boundary rules
	// see them.
	connectionNames map[string]string
}

type ConnectionToolSelector interface {
	ConnectionID() string
	SelectTools(tools []*ToolDefinition) []*ToolDefinition
}

func NewAgentToolsProvider(gateway *Gateway, connections []ConnectionToolSelector, connectionNames map[string]string) *AgentToolsProvider {
	return &AgentToolsProvider{
		connections:     connections,
		gateway:         gateway,
		connectionNames: connectionNames,
	}
}

// PrepareAllowedContext gives the tools of the agent's connections that
// allowed reports true for.
func (m *AgentToolsProvider) PrepareAllowedContext(ctx context.Context, conversation conversation.Conversation, _ conversation.RequestID, allowed func(boundary.Provided) bool) (agentcontext.Context, error) {
	prepared := make([]*preparedTools, 0, len(m.connections))
	for _, connection := range m.connections {
		p, err := m.gateway.prepareTools(ctx, connection.ConnectionID(), conversation)
		if err != nil {
			return nil, err
		}
		prepared = append(prepared, p)
	}
	// A tool that takes resources is offered once the conversation holds
	// what it takes. Resources only ever grow, so what is read here holds for
	// the step.
	heldMediaTypes, err := conversation.ResourceArgumentMediaTypes(ctx)
	if err != nil {
		return nil, err
	}
	return &agentToolsContext{provider: m, prepared: prepared, heldMediaTypes: heldMediaTypes, allowed: allowed}, nil
}

// ToolDescriber says what MCP tool an mcp:// URL calls, as boundary rules
// see it, and what input it takes. connectionNames are the names of the MCP
// connections a mesh's agents have, by ID; the mesh fills it in as it is
// built. A tool's input is read from the connection's tool list, as the
// definition the URL names.
func ToolDescriber(gateway *Gateway, connectionNames map[string]string) boundary.ToolDescriber {
	return toolDescriber{gateway: gateway, connectionNames: connectionNames}
}

type toolDescriber struct {
	gateway         *Gateway
	connectionNames map[string]string
}

func (d toolDescriber) DescribeTool(toolURL *url.URL) (boundary.Tool, error) {
	name, err := url.PathUnescape(strings.TrimPrefix(toolURL.EscapedPath(), "/"))
	if err != nil {
		return boundary.Tool{}, err
	}
	return boundary.MCPTool(toolURL.Host, d.connectionNames[toolURL.Host], name), nil
}

func (d toolDescriber) PrepareToolInput(ctx context.Context, convo conversation.Conversation, toolURL *url.URL) (boundary.ToolInputFetch, error) {
	name, err := url.PathUnescape(strings.TrimPrefix(toolURL.EscapedPath(), "/"))
	if err != nil {
		return nil, err
	}
	hash := toolURL.Query().Get("h")
	prepared, err := d.gateway.prepareTools(ctx, toolURL.Host, convo)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (messagetype.MessageType, error) {
		toolDefs, err := prepared.fetch(ctx)
		if err != nil {
			return nil, err
		}
		for _, toolDef := range toolDefs {
			if toolDef.Name != name || (hash != "" && toolDef.Hash() != hash) {
				continue
			}
			schema := toolDef.InputSchema
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object"}`)
			}
			return messagetype.MessageTypeFromRawJSONSchema(schema)
		}
		return nil, fmt.Errorf("the connection no longer offers the tool %q as it was offered", name)
	}, nil
}

type agentToolsContext struct {
	provider *AgentToolsProvider
	prepared []*preparedTools
	// heldMediaTypes are the media types of the conversation's resources a
	// tool can be handed.
	heldMediaTypes []string
	// allowed is whether the agent may be given a tool.
	allowed func(boundary.Provided) bool
}

func (c *agentToolsContext) ContextParts(context.Context, serializable.Value) ([]model.MessagePart, error) {
	return nil, nil
}

var defaultObjectSchema = json.RawMessage(`{"type":"object"}`)

func (c *agentToolsContext) ToolDefinitions(ctx context.Context) ([]*externaltool.Definition, error) {
	n := len(c.provider.connections)
	if n == 0 {
		return []*externaltool.Definition{}, nil
	}

	fetched := make([][]*ToolDefinition, n)
	if n == 1 {
		defs, err := c.prepared[0].fetch(ctx)
		if err != nil {
			return nil, err
		}
		fetched[0] = defs
	} else {
		g, gctx := errgroup.WithContext(ctx)
		for i := range n {
			g.Go(func() error {
				defs, err := c.prepared[i].fetch(gctx)
				if err != nil {
					return err
				}
				fetched[i] = defs
				return nil
			})
		}
		if err := g.Wait(); err != nil {
			return nil, err
		}
	}

	totalTools := 0
	for i, connection := range c.provider.connections {
		fetched[i] = connection.SelectTools(fetched[i])
		totalTools += len(fetched[i])
	}

	tools := make([]*externaltool.Definition, 0, totalTools)
	for i, connection := range c.provider.connections {
		connID := connection.ConnectionID()
		connName := c.provider.connectionNames[connID]
		for _, toolDef := range fetched[i] {
			if !canTakeResources(toolDef.ResourceParameters, c.heldMediaTypes) ||
				!c.allowed(boundary.MCPTool(connID, connName, toolDef.Name)) {
				continue
			}
			// A definition is built with an input schema, so this guards only a
			// provider that skipped that. The definition may be cached and
			// shared, so it is not changed here.
			schema := toolDef.InputSchema
			if len(schema) == 0 {
				schema = defaultObjectSchema
			}
			inputSchema, err := messagetype.MessageTypeFromRawJSONSchema(schema)
			if err != nil {
				return nil, fmt.Errorf("failed to parse input schema for tool %s: %w", toolDef.Name, err)
			}
			// The agent passes a resource by its handle, which the call
			// replaces with the resource's URI.
			hash := toolDef.Hash()
			var rawQuery string
			if len(toolDef.ResourceParameters) > 0 {
				inputSchema = newNotedMessageType(inputSchema, toolDef.ResourceParameters)
				query := url.Values{"h": {hash}}
				addResourceParameters(query, toolDef.ResourceParameters)
				rawQuery = query.Encode()
			} else {
				rawQuery = "h=" + hash
			}
			tools = append(tools, &externaltool.Definition{
				// The hash of the definition the model is about to be shown rides
				// back on the URL at execution, which is the only place the two are
				// tied together: a tool call names a tool, not the definition it was
				// built from. It is what lets the call be served by a provider
				// offering that same definition and nobody else.
				URL: &url.URL{
					Scheme:   "mcp",
					Host:     connID,
					Path:     "/" + toolDef.Name,
					RawPath:  "/" + url.PathEscape(toolDef.Name),
					RawQuery: rawQuery,
				},
				Name:        toolDef.Name,
				Description: toolDef.Description,
				MessageType: inputSchema,
			})
		}
	}
	return tools, nil
}

type ConnectionIDConnectionToolSelector string

func (c ConnectionIDConnectionToolSelector) ConnectionID() string {
	return string(c)
}

func (c ConnectionIDConnectionToolSelector) SelectTools(tools []*ToolDefinition) []*ToolDefinition {
	return tools
}
