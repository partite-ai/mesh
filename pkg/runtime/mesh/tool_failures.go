package mesh

import (
	"fmt"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// checkToolFailures returns an error when the tool calls in the history of an
// agent run, and the outputs about to be added to it, have failed more often
// than the mesh allows, in all or for one tool.
func (m *Mesh) checkToolFailures(history []model.MessagePart, outputs []model.MessagePart) error {
	if m.maxToolFailures <= 0 && m.maxToolFailuresPerTool <= 0 {
		return nil
	}
	c := &toolFailureCounter{toolNames: map[string]string{}, byTool: map[string]int{}}
	for _, part := range history {
		part.EncodeMessagePart(c)
	}
	for _, part := range outputs {
		part.EncodeMessagePart(c)
	}
	if m.maxToolFailures > 0 && c.total > m.maxToolFailures {
		return fmt.Errorf("tool calls failed %d times, more than the limit of %d", c.total, m.maxToolFailures)
	}
	if m.maxToolFailuresPerTool > 0 {
		for name, n := range c.byTool {
			if n > m.maxToolFailuresPerTool {
				return fmt.Errorf("tool %s failed %d times, more than the limit of %d", name, n, m.maxToolFailuresPerTool)
			}
		}
	}
	return nil
}

// toolFailureCounter counts the tool outputs that are errors, in all and by
// the name of the tool that was called.
type toolFailureCounter struct {
	model.NullMessagePartEncoder
	toolNames map[string]string
	total     int
	byTool    map[string]int
}

func (c *toolFailureCounter) EncodeModelResponsePart(part model.ModelResponsePart) {
	if use, ok := part.(model.ModelResponsePartToolUse); ok {
		c.toolNames[use.GetToolCallID()] = use.GetToolName()
	}
}

func (c *toolFailureCounter) EncodeToolOutput(callID string, _ []serializable.Value, isError bool) {
	if !isError {
		return
	}
	c.total++
	c.byTool[c.toolNames[callID]]++
}
