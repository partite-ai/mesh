package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type AgentToolsProvider struct {
	connections []ConnectionToolSelector
	gateway     *Gateway
}

type ConnectionToolSelector interface {
	ConnectionID() string
	SelectTools(tools []*ToolDefinition) []*ToolDefinition
}

func NewAgentToolsProvider(gateway *Gateway, connections []ConnectionToolSelector) *AgentToolsProvider {
	return &AgentToolsProvider{
		connections: connections,
		gateway:     gateway,
	}
}

func (m *AgentToolsProvider) GetAgentToolDefinitions(ctx context.Context, conversation conversation.Conversation, _ conversation.Request) ([]*externaltool.Definition, error) {
	tools := make([]*externaltool.Definition, 0)
	for _, connection := range m.connections {
		toolDefs, err := m.gateway.GetTools(ctx, connection.ConnectionID(), conversation)
		if err != nil {
			return nil, err
		}

		toolDefs = connection.SelectTools(toolDefs)

		for _, toolDef := range toolDefs {
			// A definition is built with an input schema, so this guards only a
			// provider that skipped that. The definition may be cached and
			// shared, so it is not changed here.
			schema := toolDef.InputSchema
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object"}`)
			}
			inputSchema, err := messagetype.MessageTypeFromRawJSONSchema(schema)
			if err != nil {
				return nil, fmt.Errorf("failed to parse input schema for tool %s: %w", toolDef.Name, err)
			}
			tools = append(tools, &externaltool.Definition{
				// The hash of the definition the model is about to be shown rides
				// back on the URL at execution, which is the only place the two are
				// tied together: a tool call names a tool, not the definition it was
				// built from. It is what lets the call be served by a provider
				// offering that same definition and nobody else.
				URL: &url.URL{
					Scheme:   "mcp",
					Host:     connection.ConnectionID(),
					Path:     "/" + toolDef.Name,
					RawPath:  "/" + url.PathEscape(toolDef.Name),
					RawQuery: url.Values{"h": {toolDef.Hash()}}.Encode(),
				},
				Name:               toolDef.Name,
				Description:        toolDef.Description,
				MessageType:        inputSchema,
				ResourceParameters: toolDef.ResourceParameters,
				Enabled:            binding.Const(true),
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

// GetAgentContextParts contributes nothing to an agent's prompt. This
// provider contributes tools alone.
func (*AgentToolsProvider) GetAgentContextParts(context.Context, conversation.Conversation, conversation.Request, serializable.Value) ([]model.MessagePart, error) {
	return nil, nil
}
