package agent

import (
	"fmt"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// responseInstructions says how the agent ends its turn: by calling one of the
// response tools of the request it is answering. A response tool looks like any
// other tool in the prompt, so nothing else marks it as the way out.
func responseInstructions(responseNames []string) model.MessagePart {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Finish the task, then call %s to end your turn.", joinToolNames(responseNames, "or"))
	if len(responseNames) > 1 {
		sb.WriteString(" Pick the one that fits what you found.")
	}
	sb.WriteString("\n\nThe arguments you pass are your answer. Nothing else you write is returned, so put the whole answer in the call.")
	sb.WriteString("\n\nDo not stop without making that call. If you do, the request fails and your work is lost.")

	return model.NewSystemInstructionsPart("response_instructions", sb.String())
}

// progressMessageInstructions asks the agent to say what it is doing before
// each call it makes. It is for an agent whose messages reach the user, who
// otherwise waits with nothing to read.
func progressMessageInstructions(responseNames []string) model.MessagePart {
	var sb strings.Builder
	sb.WriteString("The user only sees text you write in the same reply as a tool call. Text you write on its own is dropped.\n\n")
	if len(responseNames) > 0 {
		fmt.Fprintf(&sb, "Before every tool call except %s, write a sentence or two saying what you are about to do and why.", joinToolNames(responseNames, "and"))
	} else {
		sb.WriteString("Before every tool call, write a sentence or two saying what you are about to do and why.")
	}

	return model.NewSystemInstructionsPart("progress_message_instructions", sb.String())
}

// noToolCallReminder answers a reply from the model that called no tool. Such a
// reply changes nothing, so the reminder says so and gives the agent its two
// ways on.
func noToolCallReminder(responseNames []string) model.MessagePart {
	var sb strings.Builder
	sb.WriteString("You did not call a tool. No tool ran, and nobody saw what you wrote.\n\n")
	if len(responseNames) > 0 {
		fmt.Fprintf(&sb, "If you have finished the task, call %s now and put the answer in the call. If you have not, call the tool for the next step.", joinToolNames(responseNames, "or"))
	} else {
		sb.WriteString("Call the tool for the next step.")
	}

	return model.NewUserMessagePart(serializable.VString(sb.String()))
}

// joinToolNames writes tool names as a list the model reads as prose: "`a`",
// "`a` or `b`", "`a`, `b` or `c`".
func joinToolNames(names []string, conjunction string) string {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, "`"+name+"`")
	}

	switch len(quoted) {
	case 0:
		return ""
	case 1:
		return quoted[0]
	default:
		return strings.Join(quoted[:len(quoted)-1], ", ") + " " + conjunction + " " + quoted[len(quoted)-1]
	}
}
