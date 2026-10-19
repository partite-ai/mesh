// Package agentcontext is how an agent node gets what it is given beyond its
// own configuration: the tools it can call, and the parts that go in its prompt.
package agentcontext

import (
	"context"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A Provider contributes what an agent gets for its turn: the
// tools it can call, and the parts that go in its prompt.
//
// It is the extension point for anything an agent reads or acts on that the
// mesh does not provide itself. A provider returns runtime types, so the
// runtime can pass message parts along without reading them or knowing where
// they came from.
//
// PrepareAgentContext runs in the read-only transaction a step is prepared in,
// before the call to the model. It reads conversation state and loads
// configuration. The Context it returns is used with no transaction open, and
// only calls out.
type Provider interface {
	PrepareAgentContext(ctx context.Context, conversation conversation.Conversation, requestID conversation.RequestID) (Context, error)
}

// A Context is what a provider contributes to one call to the model.
//
// ContextParts is called once per node entry, on its first call, with the
// input the agent was entered with. What it returns is kept in the history for
// every later call, so the second call to the model starts with the same bytes
// as the first. A provider with nothing of one kind returns an empty slice.
type Context interface {
	ToolDefinitions(ctx context.Context) ([]*externaltool.Definition, error)
	ContextParts(ctx context.Context, input serializable.Value) ([]model.MessagePart, error)
}

// Static is a Context that holds what it contributes.
type Static struct {
	Tools []*externaltool.Definition
	Parts []model.MessagePart
}

func (c Static) ToolDefinitions(context.Context) ([]*externaltool.Definition, error) {
	return c.Tools, nil
}

func (c Static) ContextParts(context.Context, serializable.Value) ([]model.MessagePart, error) {
	return c.Parts, nil
}

// Multi is one agent's providers, read as one.
type Multi []Provider

func (mtp Multi) PrepareAgentContext(ctx context.Context, conversation conversation.Conversation, requestID conversation.RequestID) (Context, error) {
	contexts := make(Contexts, 0, len(mtp))
	for _, provider := range mtp {
		c, err := provider.PrepareAgentContext(ctx, conversation, requestID)
		if err != nil {
			return nil, err
		}
		contexts = append(contexts, c)
	}
	return contexts, nil
}

// Contexts are the contexts of several providers, read as one.
type Contexts []Context

func (mc Contexts) ToolDefinitions(ctx context.Context) ([]*externaltool.Definition, error) {
	var tools []*externaltool.Definition
	for _, c := range mc {
		providerTools, err := c.ToolDefinitions(ctx)
		if err != nil {
			return nil, err
		}
		tools = append(tools, providerTools...)
	}
	return tools, nil
}

func (mc Contexts) ContextParts(ctx context.Context, input serializable.Value) ([]model.MessagePart, error) {
	var parts []model.MessagePart
	for _, c := range mc {
		providerParts, err := c.ContextParts(ctx, input)
		if err != nil {
			return nil, err
		}
		parts = append(parts, providerParts...)
	}
	return parts, nil
}
