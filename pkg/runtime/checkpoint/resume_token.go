package checkpoint

import (
	"fmt"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// A ResumeToken refers to work in a node entry. A step token is the node's next
// step from a checkpoint. A tool call token is one action of a checkpoint; it is
// also what a reply that arrives later carries back to resume the node.
type ResumeToken struct {
	checkpoint ID
	action     string
}

func StepToken(cp ID) ResumeToken {
	return ResumeToken{checkpoint: cp}
}

func ToolCallToken(cp ID, actionID string) ResumeToken {
	return ResumeToken{checkpoint: cp, action: actionID}
}

func (t ResumeToken) Checkpoint() ID {
	return t.checkpoint
}

func (t ResumeToken) IsStep() bool {
	return t.action == ""
}

// Action is the action of a tool call token, and empty for a step token.
func (t ResumeToken) Action() string {
	return t.action
}

// Value is the token as it is stored and sent. ResumeTokenFrom reads it back.
func (t ResumeToken) Value() serializable.Value {
	if t.IsStep() {
		return serializable.NewMap(
			serializable.ObjectProperty{Key: "kind", Value: serializable.VString("step")},
			serializable.ObjectProperty{Key: "checkpoint", Value: serializable.VString(t.checkpoint)},
		)
	}
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "kind", Value: serializable.VString("tool")},
		serializable.ObjectProperty{Key: "checkpoint", Value: serializable.VString(t.checkpoint)},
		serializable.ObjectProperty{Key: "action", Value: serializable.VString(t.action)},
	)
}

func ResumeTokenFrom(v serializable.Value) (ResumeToken, error) {
	kind, _ := serializable.GetMapValue[string](v, "kind")
	cp, ok := serializable.GetMapValue[string](v, "checkpoint")
	if !ok || cp == "" {
		return ResumeToken{}, fmt.Errorf("resume token has no checkpoint")
	}
	switch kind {
	case "step":
		return StepToken(ID(cp)), nil
	case "tool":
		action, ok := serializable.GetMapValue[string](v, "action")
		if !ok || action == "" {
			return ResumeToken{}, fmt.Errorf("tool call resume token has no action")
		}
		return ToolCallToken(ID(cp), action), nil
	default:
		return ResumeToken{}, fmt.Errorf("unknown resume token kind %q", kind)
	}
}
