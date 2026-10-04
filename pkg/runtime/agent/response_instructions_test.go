package agent

import (
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestResponseInstructionsNameEveryResponseTool(t *testing.T) {
	one := instructionsText(t, responseInstructions([]string{"answer"}))
	if !strings.Contains(one, "`answer`") {
		t.Errorf("instructions do not name the response tool: %s", one)
	}
	if strings.Contains(one, "Pick the one") {
		t.Errorf("instructions ask the agent to pick between one tool: %s", one)
	}

	two := instructionsText(t, responseInstructions([]string{"answer", "escalate"}))
	if !strings.Contains(two, "`answer` or `escalate`") {
		t.Errorf("instructions do not name both response tools: %s", two)
	}
	if !strings.Contains(two, "Pick the one") {
		t.Errorf("instructions do not ask the agent to pick between the tools: %s", two)
	}
}

func TestProgressMessageInstructionsExcludeTheResponseTools(t *testing.T) {
	with := instructionsText(t, progressMessageInstructions([]string{"answer", "escalate"}))
	if !strings.Contains(with, "except `answer` and `escalate`") {
		t.Errorf("instructions do not exclude the response tools: %s", with)
	}

	without := instructionsText(t, progressMessageInstructions(nil))
	if !strings.Contains(without, "Before every tool call,") {
		t.Errorf("instructions do not cover every tool call: %s", without)
	}
	if strings.Contains(without, "except") {
		t.Errorf("instructions exclude a tool that does not exist: %s", without)
	}
}

func TestTheNoToolCallReminderSaysHowToGetGoingAgain(t *testing.T) {
	with := userPromptText(t, noToolCallReminder([]string{"answer", "escalate"}))
	if !strings.Contains(with, "call `answer` or `escalate` now") {
		t.Errorf("the reminder does not name the response tools: %s", with)
	}
	if !strings.Contains(with, "the tool for the next step") {
		t.Errorf("the reminder does not cover a task that is not finished: %s", with)
	}

	without := userPromptText(t, noToolCallReminder(nil))
	if strings.Contains(without, "finished the task") {
		t.Errorf("the reminder offers a way to finish that this turn has not: %s", without)
	}
}

func TestJoinToolNames(t *testing.T) {
	tests := []struct {
		names []string
		want  string
	}{
		{nil, ""},
		{[]string{"a"}, "`a`"},
		{[]string{"a", "b"}, "`a` or `b`"},
		{[]string{"a", "b", "c"}, "`a`, `b` or `c`"},
	}
	for _, tt := range tests {
		if got := joinToolNames(tt.names, "or"); got != tt.want {
			t.Errorf("joinToolNames(%v) = %q, want %q", tt.names, got, tt.want)
		}
	}
}

// instructionsText reads the text of a system instructions part, and fails the
// test if the part is anything else.
func instructionsText(t *testing.T, part model.MessagePart) string {
	t.Helper()
	var enc readInstructionsEncoder
	part.EncodeMessagePart(&enc)
	if enc.sectionName == "" {
		t.Fatalf("part is not a system instructions part")
	}
	return enc.text
}

// userPromptText reads the text of a user message part, and fails the test if
// the part is anything else.
func userPromptText(t *testing.T, part model.MessagePart) string {
	t.Helper()
	var enc readUserPromptEncoder
	part.EncodeMessagePart(&enc)
	if enc.text == "" {
		t.Fatalf("part is not a user message part holding text")
	}
	return enc.text
}

type readInstructionsEncoder struct {
	model.NullMessagePartEncoder
	sectionName string
	text        string
}

func (e *readInstructionsEncoder) EncodeSystemInstructionsPart(sectionName, text string) {
	e.sectionName = sectionName
	e.text = text
}

type readUserPromptEncoder struct {
	model.NullMessagePartEncoder
	text string
}

func (e *readUserPromptEncoder) EncodeUserPromptPart(data serializable.Value) {
	if s, ok := data.(serializable.VString); ok {
		e.text = string(s)
	}
}
