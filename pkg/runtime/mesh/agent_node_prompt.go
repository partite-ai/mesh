package mesh

import (
	"context"
	"slices"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/grounding"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// agentConfig is what an agent node is: who it is, what it does, and which
// model it runs on.
type agentConfig struct {
	identity         string
	taskInstructions string
	tags             map[string]string
	complexity       model.Complexity
}

// promptInput is what one call to the model is built from.
type promptInput struct {
	// History is the conversation of the node entry so far.
	History []model.MessagePart

	Tools []*externaltool.Definition

	// ResponseTools end the turn: calling one sends the agent's answer to
	// whoever asked for the work. They are offered alongside Tools, and the
	// prompt also says that calling one is how the agent finishes.
	ResponseTools []*externaltool.Definition

	// Resources are the conversation's resources, by their handles. The
	// encoders show a resource where the prompt refers to it, and a tool call
	// that passes a handle is checked against them.
	Resources *model.Resources

	// ConversationTags and RequestTags are what the agent's bindings read, such
	// as the one that says whether a tool is enabled.
	ConversationTags []*conversation.Tag
	RequestTags      []*conversation.Tag

	// SendProgressMessages is whether a message the agent writes next to a
	// tool call reaches the user. The agent is asked to write one only when it
	// does.
	SendProgressMessages bool
}

// agentPrompt is one call to the model, and what its response is read against.
type agentPrompt struct {
	parts         []model.MessagePart
	tools         map[string]*externaltool.Definition
	responseNames []string
	resources     *model.Resources
}

func (c *agentConfig) buildPrompt(ctx context.Context, in *promptInput) *agentPrompt {
	systemPromptSection := make(
		[]model.MessagePart,
		0,
		6+len(in.Tools)+len(in.ResponseTools),
	)

	if c.identity != "" {
		systemPromptSection = append(systemPromptSection, model.NewIdentityPart(c.identity))
	}
	if c.taskInstructions != "" {
		systemPromptSection = append(systemPromptSection, model.NewTaskInstructionsPart(c.taskInstructions))
	}

	// The bindings of this agent read the tags of the request and of its
	// conversation, such as the one that says whether a tool is enabled.
	vars := newTagVariables(in.ConversationTags, in.RequestTags)

	tools := enabledTools(ctx, vars, in.Tools)
	responseTools := enabledTools(ctx, vars, in.ResponseTools)

	// A tool the history defines is offered where the history defines it, as
	// a tool that became available there, and not in the tool list.
	definedInHistory := make(map[string]bool)
	for _, part := range in.History {
		if def, ok := part.(model.ToolDefinitionPart); ok {
			definedInHistory[def.Name] = true
		}
	}

	enabledToolsMessageTypes := make([]serializable.Type, 0, len(tools)+len(responseTools))
	enabledDefinitions := make(map[string]*externaltool.Definition, len(tools)+len(responseTools))
	for _, def := range slices.Concat(tools, responseTools) {
		enabledDefinitions[def.Name] = def
		switch t := def.MessageType.(type) {
		case messagetype.InternalMessageType:
			enabledToolsMessageTypes = append(enabledToolsMessageTypes, t.ToSerializableType())
		}
		if !definedInHistory[def.Name] {
			systemPromptSection = append(systemPromptSection, ToolDefinitionPart(def))
		}
	}

	responseNames := make([]string, 0, len(responseTools))
	for _, def := range responseTools {
		responseNames = append(responseNames, def.Name)
	}

	if len(responseNames) > 0 {
		systemPromptSection = append(systemPromptSection, responseInstructions(responseNames))
	}
	if in.SendProgressMessages {
		systemPromptSection = append(systemPromptSection, progressMessageInstructions(responseNames))
	}

	groundingInstructions, needsGrounding := grounding.GetGroundingInstructions(enabledToolsMessageTypes)
	if needsGrounding {
		systemPromptSection = append(systemPromptSection, model.NewSystemInstructionsPart("citation_instructions", groundingInstructions))
	}

	// The resources render nothing here. They let the encoders show each
	// resource where the prompt refers to it.
	systemPromptSection = append(systemPromptSection, model.NewResourcesPart(in.Resources))

	requestParts := slices.Clip(systemPromptSection)
	for _, part := range in.History {
		// A tool defined in the history is offered as it is defined now, and
		// not at all while it is disabled.
		if defined, ok := part.(model.ToolDefinitionPart); ok {
			current, enabled := enabledDefinitions[defined.Name]
			if !enabled {
				continue
			}
			part = ToolDefinitionPart(current)
		}
		requestParts = append(requestParts, part)
	}

	return &agentPrompt{
		parts:         requestParts,
		tools:         enabledDefinitions,
		responseNames: responseNames,
		resources:     in.Resources,
	}
}

// enabledTools are the definitions whose Enabled binding evaluates to true. A
// binding that does not evaluate disables its tool.
func enabledTools(ctx context.Context, vars tagVariables, defs []*externaltool.Definition) []*externaltool.Definition {
	enabled := make([]*externaltool.Definition, 0, len(defs))
	for _, def := range defs {
		on, err := def.Enabled.Eval(vars)
		if err != nil {
			log.Error(ctx, "failed to evaluate action enabled", "action", def.Name, "error", err)
			continue
		}
		if on {
			enabled = append(enabled, def)
		}
	}
	return enabled
}
