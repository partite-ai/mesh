package checkpoint_test

import (
	"bytes"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A token reads back as it was written, also after a trip through JSON, which
// is how the outbox and SQS carry it.
func TestAResumeTokenRoundTrips(t *testing.T) {
	for _, token := range []checkpoint.ResumeToken{
		checkpoint.StepToken("cp-1"),
		checkpoint.ToolCallToken("cp-2", "call-1"),
	} {
		raw, err := serializable.AppendValueJSON(nil, token.Value())
		if err != nil {
			t.Fatalf("AppendValueJSON: %v", err)
		}
		value, err := serializable.ReadValueJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadValueJSON: %v", err)
		}
		got, err := checkpoint.ResumeTokenFrom(value)
		if err != nil {
			t.Fatalf("ResumeTokenFrom(%s): %v", raw, err)
		}
		if got != token {
			t.Errorf("%s read back as %+v, want %+v", raw, got, token)
		}
	}
}

func TestABadResumeTokenIsRejected(t *testing.T) {
	prop := func(k, v string) serializable.ObjectProperty {
		return serializable.ObjectProperty{Key: k, Value: serializable.VString(v)}
	}
	for name, value := range map[string]serializable.Value{
		"unknown kind":          serializable.NewMap(prop("kind", "frame"), prop("checkpoint", "cp-1")),
		"no kind":               serializable.NewMap(prop("checkpoint", "cp-1")),
		"no checkpoint":         serializable.NewMap(prop("kind", "step")),
		"tool call, no action":  serializable.NewMap(prop("kind", "tool"), prop("checkpoint", "cp-1")),
		"not a map":             serializable.VString("cp-1"),
		"empty checkpoint name": serializable.NewMap(prop("kind", "step"), prop("checkpoint", "")),
	} {
		if _, err := checkpoint.ResumeTokenFrom(value); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func state(final bool, hasChild bool, results map[string]*checkpoint.Result, suspended map[string]bool) *checkpoint.State {
	return &checkpoint.State{
		Checkpoint: &checkpoint.Checkpoint{
			ID:    "cp-1",
			Final: final,
			Actions: []*checkpoint.Action{
				{ActionID: "a", ActionType: checkpoint.ActionTypeCallTool},
			},
		},
		Results:   results,
		Suspended: suspended,
		HasChild:  hasChild,
	}
}

func TestWhenTheNextStepIsDue(t *testing.T) {
	done := map[string]*checkpoint.Result{"a": {ActionID: "a"}}
	tests := []struct {
		name string
		st   *checkpoint.State
		want bool
	}{
		{"every action has a result", state(false, false, done, nil), true},
		{"an action has no result", state(false, false, nil, nil), false},
		{"an action is suspended", state(false, false, nil, map[string]bool{"a": true}), false},
		{"the step was taken", state(false, true, done, nil), false},
		{"the checkpoint is final", state(true, false, done, nil), false},
	}
	for _, tt := range tests {
		if got := tt.st.StepDue(); got != tt.want {
			t.Errorf("%s: StepDue = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestWhenAToolCallIsDue(t *testing.T) {
	if !state(false, false, nil, nil).ToolCallDue("a") {
		t.Error("a new call is not due")
	}
	if state(false, false, nil, map[string]bool{"a": true}).ToolCallDue("a") {
		t.Error("a suspended call is due to run again")
	}
	if !state(false, false, nil, map[string]bool{"a": true}).ResultDue("a") {
		t.Error("a suspended call cannot take its reply")
	}
	done := state(false, false, map[string]*checkpoint.Result{"a": {ActionID: "a"}}, nil)
	if done.ToolCallDue("a") || done.ResultDue("a") {
		t.Error("a call with a result is still due")
	}
	if state(false, false, nil, nil).ToolCallDue("b") {
		t.Error("an unknown action is due")
	}
}
