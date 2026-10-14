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

	// followUp are the parts that go after the response in the history: the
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

func interpretResponse(ctx context.Context, prompt *agentPrompt, response []model.ModelResponsePart) *interpretation {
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

			action, err := selectTool(def, prompt.resources, v.GetToolCallID(), v.GetInput())
			if err != nil {
				log.Info(ctx, "failed to invoke tool", "tool", v.GetToolName(), "error", err)
				out.followUp = append(out.followUp, model.NewToolOutputPart(
					v.GetToolCallID(),
					[]serializable.Value{serializable.VString(err.Error())},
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
