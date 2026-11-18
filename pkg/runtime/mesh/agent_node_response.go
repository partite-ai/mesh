package mesh

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// An interpretation is what one response from the model means for the agent.
// Either it selected actions, or the model is asked again with the parts in
// followUp added after its response.
type interpretation struct {
	actions []*selectedAction

	// followUp are the parts that follow the response in the history: the
	// output of each tool call that was refused, and a reminder when the model
	// called no tool at all.
	followUp []model.MessagePart

	// progress is what the model wrote next to the calls it made. It reaches
	// the user only when the calls select actions.
	progress []model.ModelResponsePart
}

func (i *interpretation) reprompt() bool {
	return len(i.actions) == 0
}

// interpretResponse reads the model's response. A call whose input refers to
// a resource the model may not use is refused, so the model can't hand on a
// handle it was never shown.
func interpretResponse(ctx context.Context, prompt *agentPrompt, resources *model.Resources, response []model.ModelResponsePart) *interpretation {
	var out interpretation
	hasToolCalls := false
	for _, part := range response {
		switch v := part.(type) {
		case model.ModelResponsePartText, model.ModelResponsePartThinking:
			out.progress = append(out.progress, v)
		case model.ModelResponsePartToolUse:
			hasToolCalls = true
			def, ok := prompt.tools[v.GetToolName()]
			if !ok {
				out.followUp = append(out.followUp, model.NewToolOutputPart(
					v.GetToolCallID(),
					[]serializable.Value{
						serializable.VString(fmt.Sprintf("Tool %s does not exist.", v.GetToolName())),
					},
					true,
				))
				continue
			}

			action, err := selectTool(def, v.GetToolCallID(), v.GetInput())
			if err != nil {
				log.Info(ctx, "failed to invoke tool", "tool", v.GetToolName(), "error", err)
				out.followUp = append(out.followUp, model.NewToolOutputPart(
					v.GetToolCallID(),
					[]serializable.Value{serializable.VString(err.Error())},
					true,
				))
				continue
			}

			// A model's input holds no references until the tool's type makes
			// them, so the input checked is the one selectTool returns.
			if handle, ok := unusableResourceHandle(resources, action.input); ok {
				out.followUp = append(out.followUp, model.NewToolOutputPart(
					v.GetToolCallID(),
					[]serializable.Value{
						serializable.VString(fmt.Sprintf("%q is not a resource of this conversation.", handle)),
					},
					true,
				))
				continue
			}
			out.actions = append(out.actions, action)
		}
	}

	if len(out.actions) == 0 {
		out.progress = nil
		if !hasToolCalls {
			out.followUp = append(out.followUp, noToolCallReminder(prompt.responseNames))
		}
	}
	return &out
}

// unusableResourceHandle returns the first handle input refers to that the
// model may not use: one it can't see, or one it may not refer to.
func unusableResourceHandle(resources *model.Resources, input serializable.Value) (string, bool) {
	for _, handle := range model.ResourceHandles(input) {
		h, ok := resources.Handle(handle)
		if !ok || !h.Resource().ReferableByModel() {
			return handle, true
		}
	}
	return "", false
}
