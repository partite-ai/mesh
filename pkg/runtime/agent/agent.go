package agent

import (
	"context"
	"fmt"
	"slices"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/grounding"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type Agent struct {
	identity         string
	taskInstructions string
	tags             map[string]string
	complexity       model.Complexity
}

func NewAgent(
	identity, taskInstructions string,
	tags map[string]string,
	complexity model.Complexity,
) *Agent {
	return &Agent{
		identity:         identity,
		taskInstructions: taskInstructions,
		tags:             tags,
		complexity:       complexity,
	}
}

func (a *Agent) HandleRequest(ctx context.Context, request *Request) (*Response, error) {
	return a.handleRequest(ctx, request)
}

func (a *Agent) handleRequest(ctx context.Context, request *Request) (*Response, error) {
	systemPromptSection := make(
		[]model.MessagePart,
		0,
		6+len(request.Tools)+len(request.ResponseTools),
	)

	toolsByName := make(map[string]agentToolHandler, len(systemPromptSection))

	if a.identity != "" {
		systemPromptSection = append(systemPromptSection, model.NewIdentityPart(a.identity))
	}
	if a.taskInstructions != "" {
		systemPromptSection = append(systemPromptSection, model.NewTaskInstructionsPart(a.taskInstructions))
	}

	// The bindings of this agent read the tags of the request and of its
	// conversation, such as the one that says whether a tool is enabled.
	vars := newTagVariables(request.ConversationTags, request.RequestTags)

	tools := enabledTools(ctx, vars, request.Tools)
	responseTools := enabledTools(ctx, vars, request.ResponseTools)

	// A tool the history defines is offered where the history defines it, as
	// a tool that became available there, and not in the tool list.
	definedInHistory := make(map[string]bool)
	for _, part := range request.ConversationHistory {
		if def, ok := part.(model.ToolDefinitionPart); ok {
			definedInHistory[def.Name] = true
		}
	}

	enabledToolsMessageTypes := make([]serializable.Type, 0, len(tools)+len(responseTools))
	enabledDefinitions := make(map[string]*externaltool.Definition, len(tools)+len(responseTools))
	for _, def := range slices.Concat(tools, responseTools) {
		toolsByName[def.Name] = externalToolHandler{def}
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
	if request.Interactor.SendProgressMessages() {
		systemPromptSection = append(systemPromptSection, progressMessageInstructions(responseNames))
	}

	groundingInstructions, needsGrounding := grounding.GetGroundingInstructions(enabledToolsMessageTypes)
	if needsGrounding {
		systemPromptSection = append(systemPromptSection, model.NewSystemInstructionsPart("citation_instructions", groundingInstructions))
	}

	// The resources render nothing here. They let the encoders show each
	// resource where the prompt refers to it.
	systemPromptSection = append(systemPromptSection, model.NewResourcesPart(request.Resources))

	conversationState := make([]model.MessagePart, len(request.ConversationHistory))
	copy(conversationState, request.ConversationHistory)

	for {
		if err := eventhooks.OnModelIteration(ctx); err != nil {
			return nil, err
		}

		completedInteraction, actions, newConversationState, err := a.sendRequestToModel(ctx, request, systemPromptSection, conversationState, enabledDefinitions, toolsByName, responseNames)
		if err != nil {
			return nil, err
		}

		if completedInteraction {
			return &Response{
				ConversationHistory: newConversationState,
				SelectedActions:     actions,
			}, nil
		}
		conversationState = newConversationState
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

func (a *Agent) sendRequestToModel(ctx context.Context, request *Request, systemPrompt []model.MessagePart, conversationState []model.MessagePart, enabledDefinitions map[string]*externaltool.Definition, toolsByName map[string]agentToolHandler, responseNames []string) (completedInteraction bool, actions []*Action, newConversationState []model.MessagePart, err error) {
	requestParts := slices.Clip(systemPrompt)
	for _, part := range conversationState {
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

	trace.AddUserMessage(ctx, requestParts)

	m := request.ModelSet.ModelFor(ctx, a.complexity, a.tags)

	agentCtx := trace.AgentStart(ctx)
	responseParts, err := m.HandleRequest(agentCtx, model.NewRequest(requestParts...))
	if err != nil {
		trace.AgentError(agentCtx, responseParts, err)

		err = eventhooks.OnModelError(ctx, err)
		if err == nil {
			// Error policy decided to retry
			return false, nil, conversationState, nil
		}
		return true, nil, conversationState, err
	}
	trace.AgentEnd(agentCtx, responseParts)

	var pendingResponseParts []model.MessagePart
	var callResultParts []model.MessagePart
	var userParts []model.ModelResponsePart
	hasToolCalls := false
	toolSucceeded := false
partsLoop:
	for _, part := range responseParts {
		pendingResponseParts = append(pendingResponseParts, part)
		switch v := part.(type) {
		case model.ModelResponsePartText, model.ModelResponsePartThinking:
			userParts = append(userParts, v)
		case model.ModelResponsePartToolUse:
			hasToolCalls = true
			tool, ok := toolsByName[v.GetToolName()]
			if !ok {
				if err := eventhooks.OnUnknownTool(ctx, v.GetToolName()); err != nil {
					return true, nil, conversationState, err
				}

				callResultParts = append(callResultParts, model.NewToolOutputPart(
					v.GetToolCallID(),
					[]serializable.Value{
						serializable.VString(fmt.Sprintf("Tool %s does not exist.", v.GetToolName())),
					},
					true,
				))

				continue partsLoop
			}

			result, err := tool.handle(ctx, request, v.GetToolCallID(), v.GetInput())
			if err != nil {
				log.Info(ctx, "failed to invoke tool", "tool", v.GetToolName(), "error", err)
				callResultParts = append(callResultParts, model.NewToolOutputPart(
					v.GetToolCallID(),
					[]serializable.Value{
						serializable.VString(err.Error()),
					},
					true,
				))

				continue partsLoop
			}

			toolSucceeded = true
			switch result := result.(type) {
			case []serializable.Value:
				callResultParts = append(callResultParts, model.NewToolOutputPart(
					v.GetToolCallID(),
					result,
					false,
				))
			case *Action:
				actions = append(actions, result)
			default:
				panic(fmt.Errorf("unexpected result type %T", result))
			}
		}
	}

	if toolSucceeded {
		for _, part := range userParts {
			switch v := part.(type) {
			case model.ModelResponsePartText:
				request.Interactor.SendMessage(ctx, v.GetText())
			case model.ModelResponsePartThinking:
				request.Interactor.SendThinking(ctx, v.GetThoughts())
			}
		}
	}

	conversationState = append(conversationState, pendingResponseParts...)
	conversationState = append(conversationState, callResultParts...)

	if len(actions) > 0 {
		return true, actions, conversationState, nil
	}

	if !hasToolCalls {
		conversationState = append(conversationState, noToolCallReminder(responseNames))
	}
	return false, nil, conversationState, nil
}
