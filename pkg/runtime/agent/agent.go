package agent

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/grounding"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type Agent struct {
	identity         string
	taskInstructions string
	memorySlots      []*MemorySlot
	tags             map[string]string
	complexity       model.Complexity
}

func NewAgent(
	identity, taskInstructions string,
	memorySlots []*MemorySlot,
	tags map[string]string,
	complexity model.Complexity,
) *Agent {
	return &Agent{
		identity:         identity,
		taskInstructions: taskInstructions,
		memorySlots:      memorySlots,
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
		2+len(a.memorySlots)+len(request.Tools),
	)

	toolsByName := make(map[string]agentToolHandler, len(systemPromptSection))

	if a.identity != "" {
		systemPromptSection = append(systemPromptSection, model.NewIdentityPart(a.identity))
	}
	if a.taskInstructions != "" {
		systemPromptSection = append(systemPromptSection, model.NewTaskInstructionsPart(a.taskInstructions))
	}

	vars := &slotVars{
		ctx:   ctx,
		ms:    request.Memory,
		slots: make(map[string]*MemorySlot, len(a.memorySlots)),
	}
	for _, slot := range a.memorySlots {
		vars.slots[slot.Name] = slot
	}

	for _, slot := range a.memorySlots {
		canRead, err := slot.AgentCanRead.Eval(vars)
		if err != nil {
			log.Error(ctx, "failed to evaluate canRead", "slot", slot.Name, "error", err)
			canRead = false
		}
		canWrite, err := slot.AgentCanWrite.Eval(vars)
		if err != nil {
			log.Error(ctx, "failed to evaluate canWrite", "slot", slot.Name, "error", err)
			canWrite = false
		}

		if canWrite {
			toolsByName["Memorize_"+slot.Name] = memorizeSlotHandler{slot}
			toolsByName["Forget_"+slot.Name] = forgetSlotHandler{slot}
		}

		var value serializable.Value
		if canRead {
			value, err = request.Memory.Get(ctx, slot.Scope, slot.Name)
			if err != nil {
				return nil, fmt.Errorf("failed to read memory slot %s: %w", slot.Name, err)
			}
		}

		if canRead || canWrite {
			systemPromptSection = append(systemPromptSection, &slotPart{slot, canRead, canWrite, value})
		}
	}

	allTools := make([]*externaltool.Definition, 0, len(request.Tools))
	allTools = append(allTools, request.Tools...)

	enabledToolsMessageTypes := make([]serializable.Type, 0, len(allTools))
	for _, def := range allTools {
		enabled, err := def.Enabled.Eval(vars)
		if err != nil {
			log.Error(ctx, "failed to evaluate action enabled", "action", def.Name, "error", err)
			enabled = false
		}
		if !enabled {
			continue
		}
		toolsByName[def.Name] = externalToolHandler{def}
		switch t := def.MessageType.(type) {
		case messagetype.InternalMessageType:
			enabledToolsMessageTypes = append(enabledToolsMessageTypes, t.ToSerializableType())
		}
		systemPromptSection = append(systemPromptSection, externalToolDefinitionPart{def})
	}

	groundingInstructions, needsGrounding := grounding.GetGroundingInstructions(enabledToolsMessageTypes)
	if needsGrounding {
		systemPromptSection = append(systemPromptSection, model.NewSystemInstructionsPart("citation_instructions", groundingInstructions))
	}

	artifactsPart, err := newArtifactsPromptPart(request.Artifacts)
	if err != nil {
		return nil, fmt.Errorf("failed to create artifacts prompt part: %w", err)
	}
	for _, op := range artifactsPart.uniqueOperations {
		toolsByName[op.name] = artifactOperationHandler{op, artifactsPart.artifactMap}
	}

	systemPromptSection = append(systemPromptSection, artifactsPart)

	conversationState := make([]model.MessagePart, len(request.ConversationHistory))
	copy(conversationState, request.ConversationHistory)

	for {
		if err := eventhooks.OnModelIteration(ctx); err != nil {
			return nil, err
		}

		completedInteraction, actions, newConversationState, err := a.sendRequestToModel(ctx, request, systemPromptSection, conversationState, toolsByName)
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

func (a *Agent) sendRequestToModel(ctx context.Context, request *Request, systemPrompt []model.MessagePart, conversationState []model.MessagePart, toolsByName map[string]agentToolHandler) (completedInteraction bool, actions []*Action, newConversationState []model.MessagePart, err error) {
	requestParts := systemPrompt
	requestParts = append(requestParts, conversationState...)

	trace.AddUserMessage(ctx, requestParts)

	m := request.ModelSet.ModelFor(ctx, a.complexity, a.tags)

	agentCtx := trace.AgentStart(ctx)
	responseParts, err := m.HandleRequest(agentCtx, requestParts)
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
		conversationState = append(conversationState, model.NewUserMessagePart(
			serializable.VString("Your response did not contain any actions. Ensure you are using the appropriate tools to communicate with the system."),
		))
	}
	return false, nil, conversationState, nil
}

type slotVars struct {
	ctx   context.Context
	ms    memory.Store
	slots map[string]*MemorySlot
}

func (sv *slotVars) Variable(name string) (any, bool) {
	slot, ok := sv.slots[name]
	if !ok {
		return nil, false
	}
	v, err := sv.ms.Get(sv.ctx, slot.Scope, slot.Name)
	if err != nil {
		return nil, false
	}
	return v, true
}
