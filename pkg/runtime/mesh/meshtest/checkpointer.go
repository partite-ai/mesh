// Package meshtest holds tests that every store the mesh runs on must pass.
package meshtest

import (
	"context"
	"errors"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A Store is a store the mesh runs on, under test.
type Store interface {
	Checkpointer() mesh.Checkpointer

	// NewRequest adds a conversation with one request.
	NewRequest(t *testing.T) (conversation.Conversation, conversation.RequestID)

	// InTx runs fn in a write transaction.
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// TestCheckpointer runs the checkpointer tests. newStore makes an empty store
// for each test.
func TestCheckpointer(t *testing.T, newStore func(t *testing.T) Store) {
	tests := []struct {
		name string
		run  func(t *testing.T, s *checkpointerTest)
	}{
		{"EntryCheckpoint", testEntryCheckpoint},
		{"ChildCheckpoint", testChildCheckpoint},
		{"OneChildPerCheckpoint", testOneChildPerCheckpoint},
		{"OneResultPerAction", testOneResultPerAction},
		{"OneSuspensionPerAction", testOneSuspensionPerAction},
		{"ResponsesResumeTheCall", testResponsesResumeTheCall},
		{"History", testHistory},
		{"Failure", testFailure},
		{"CountSteps", testCountSteps},
		{"OtherConversation", testOtherConversation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.run(t, &checkpointerTest{t: t, store: newStore(t)})
		})
	}
}

type checkpointerTest struct {
	t     *testing.T
	store Store
}

func (s *checkpointerTest) do(fn func(ctx context.Context, c mesh.Checkpointer) error) error {
	return s.store.InTx(s.t.Context(), func(ctx context.Context) error {
		return fn(ctx, s.store.Checkpointer())
	})
}

func (s *checkpointerTest) add(convo conversation.Conversation, n *checkpoint.New) (checkpoint.ID, error) {
	var id checkpoint.ID
	err := s.do(func(ctx context.Context, c mesh.Checkpointer) error {
		var err error
		id, err = c.AddCheckpoint(ctx, convo, n)
		return err
	})
	return id, err
}

func (s *checkpointerTest) mustAdd(convo conversation.Conversation, n *checkpoint.New) checkpoint.ID {
	s.t.Helper()
	id, err := s.add(convo, n)
	if err != nil {
		s.t.Fatalf("add checkpoint: %v", err)
	}
	return id
}

func (s *checkpointerTest) load(convo conversation.Conversation, id checkpoint.ID) *checkpoint.State {
	s.t.Helper()
	var st *checkpoint.State
	err := s.do(func(ctx context.Context, c mesh.Checkpointer) error {
		var err error
		st, err = c.Load(ctx, convo, id)
		return err
	})
	if err != nil {
		s.t.Fatalf("load %s: %v", id, err)
	}
	return st
}

func text(s string) serializable.Value {
	return serializable.VString(s)
}

func toolCall(id string) *checkpoint.Action {
	return &checkpoint.Action{
		ActionID:   id,
		ActionType: checkpoint.ActionTypeCallTool,
		Target:     text("tool-" + id),
		Input:      serializable.NewMap(serializable.ObjectProperty{Key: "arg", Value: text(id)}),
	}
}

func texts(t *testing.T, values []serializable.Value) []string {
	t.Helper()
	out := make([]string, 0, len(values))
	for _, v := range values {
		s, ok := v.(serializable.VString)
		if !ok {
			t.Fatalf("value %v is not a string", v)
		}
		out = append(out, string(s))
	}
	return out
}

func testEntryCheckpoint(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	id := s.mustAdd(convo, &checkpoint.New{
		RequestID: req,
		NodeID:    "agent",
		ResponseLinks: []*checkpoint.ResponseLink{{
			LinkID:                "link",
			ResponseName:          "answer",
			CompletedCheckpointID: "caller",
			CompletedActionID:     "call",
		}},
		Parts:   []serializable.Value{text("input")},
		Actions: []*checkpoint.Action{toolCall("a"), toolCall("b")},
	})

	st := s.load(convo, id)
	if st.ID != id || st.Entry != id || st.Parent != "" || st.Depth != 0 {
		t.Errorf("entry checkpoint: id %q entry %q parent %q depth %d", st.ID, st.Entry, st.Parent, st.Depth)
	}
	if st.RequestID != req || st.NodeID != "agent" || st.Final || st.Failure != nil || st.HasChild {
		t.Errorf("entry checkpoint: %+v", st.Checkpoint)
	}
	if len(st.ResponseLinks) != 1 || *st.ResponseLinks[0] != (checkpoint.ResponseLink{
		LinkID: "link", ResponseName: "answer", CompletedCheckpointID: "caller", CompletedActionID: "call",
	}) {
		t.Errorf("response links: %+v", st.ResponseLinks)
	}
	if len(st.Actions) != 2 || st.Actions[0].ActionID != "a" || st.Actions[1].ActionID != "b" {
		t.Fatalf("actions: %+v", st.Actions)
	}
	a := st.Actions[0]
	if a.ActionType != checkpoint.ActionTypeCallTool || a.Target != text("tool-a") {
		t.Errorf("action a: %+v", a)
	}
	if arg, _ := serializable.GetMapValue[string](a.Input, "arg"); arg != "a" {
		t.Errorf("action a input: %v", a.Input)
	}
	if len(st.Results) != 0 || len(st.Suspended) != 0 || st.Outstanding() != 2 {
		t.Errorf("a new checkpoint has results %v and suspensions %v", st.Results, st.Suspended)
	}
}

func testChildCheckpoint(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	entry := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent"})
	child := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: entry})
	grandchild := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: child, Final: true})

	if !s.load(convo, entry).HasChild {
		t.Error("the entry checkpoint has no child")
	}
	st := s.load(convo, grandchild)
	if st.Parent != child || st.Entry != entry || st.Depth != 2 || !st.Final || st.HasChild {
		t.Errorf("grandchild: parent %q entry %q depth %d final %v has child %v", st.Parent, st.Entry, st.Depth, st.Final, st.HasChild)
	}
}

func testOneChildPerCheckpoint(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	entry := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent"})
	first := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: entry, Parts: []serializable.Value{text("first")}})

	_, err := s.add(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: entry, Parts: []serializable.Value{text("second")}})
	if !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("second child: err = %v, want ErrNotDue", err)
	}

	var history []serializable.Value
	if err := s.do(func(ctx context.Context, c mesh.Checkpointer) error {
		var err error
		history, err = c.History(ctx, convo, first)
		return err
	}); err != nil {
		t.Fatalf("history: %v", err)
	}
	if got := texts(t, history); len(got) != 1 || got[0] != "first" {
		t.Errorf("history = %v, want [first]", got)
	}
}

func testOneResultPerAction(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	id := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Actions: []*checkpoint.Action{toolCall("a"), toolCall("b")}})

	addResult := func(r *checkpoint.Result) error {
		return s.do(func(ctx context.Context, c mesh.Checkpointer) error {
			return c.AddResult(ctx, convo, id, r)
		})
	}
	if err := addResult(&checkpoint.Result{ActionID: "b", Results: []serializable.Value{text("one"), text("two")}, IsError: true}); err != nil {
		t.Fatalf("add result: %v", err)
	}
	if err := addResult(&checkpoint.Result{ActionID: "b", Results: []serializable.Value{text("again")}}); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("second result: err = %v, want ErrNotDue", err)
	}

	st := s.load(convo, id)
	r, ok := st.Results["b"]
	if !ok || !r.IsError || r.ActionID != "b" {
		t.Fatalf("result of b: %+v", r)
	}
	if got := texts(t, r.Results); len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Errorf("result values = %v", got)
	}
	if st.Outstanding() != 1 || st.ResultDue("b") || !st.ResultDue("a") {
		t.Errorf("outstanding %d, b due %v, a due %v", st.Outstanding(), st.ResultDue("b"), st.ResultDue("a"))
	}
}

func testOneSuspensionPerAction(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	id := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Actions: []*checkpoint.Action{toolCall("a")}})

	suspend := func() error {
		return s.do(func(ctx context.Context, c mesh.Checkpointer) error {
			return c.AddSuspension(ctx, convo, id, "a", "test.wait", nil)
		})
	}
	if err := suspend(); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if err := suspend(); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("second suspension: err = %v, want ErrNotDue", err)
	}

	st := s.load(convo, id)
	if !st.Suspended["a"] || st.ToolCallDue("a") || !st.ResultDue("a") {
		t.Errorf("suspended %v, call due %v, result due %v", st.Suspended["a"], st.ToolCallDue("a"), st.ResultDue("a"))
	}
}

// A call whose suspension has its response is due to resume from it, with what
// it waited for and the state it saved. It can suspend again, and resumes from
// its latest suspension. Each suspension takes one response.
func testResponsesResumeTheCall(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	id := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Actions: []*checkpoint.Action{toolCall("a")}})
	suspend := func(waitName, state string) error {
		return s.do(func(ctx context.Context, c mesh.Checkpointer) error {
			return c.AddSuspension(ctx, convo, id, "a", waitName, text(state))
		})
	}
	respond := func(v string, isError bool) error {
		return s.do(func(ctx context.Context, c mesh.Checkpointer) error {
			return c.AddResumeResponse(ctx, convo, id, "a", externaltool.ResumeResponse{Value: text(v), IsError: isError})
		})
	}

	if err := respond("too soon", false); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("resuming a call that doesn't wait: err = %v, want ErrNotDue", err)
	}
	if err := suspend("test.first", "first state"); err != nil {
		t.Fatal(err)
	}
	if err := respond("first", false); err != nil {
		t.Fatal(err)
	}
	if err := respond("again", false); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("a second response: err = %v, want ErrNotDue", err)
	}
	st := s.load(convo, id)
	r := st.Resumptions["a"]
	if st.Suspended["a"] || !st.ToolCallDue("a") || r == nil || r.WaitName != "test.first" || r.State != text("first state") || r.Response.Value != text("first") || r.Response.IsError {
		t.Fatalf("responded: suspended %v, due %v, resumption %+v", st.Suspended["a"], st.ToolCallDue("a"), r)
	}

	if err := suspend("test.second", "second state"); err != nil {
		t.Fatalf("suspending again: %v", err)
	}
	if st := s.load(convo, id); !st.Suspended["a"] || st.ToolCallDue("a") || st.Resumptions["a"] != nil {
		t.Fatalf("suspended again: suspended %v, due %v, resumption %+v", st.Suspended["a"], st.ToolCallDue("a"), st.Resumptions["a"])
	}
	if err := respond("second", true); err != nil {
		t.Fatal(err)
	}
	r = s.load(convo, id).Resumptions["a"]
	if r == nil || r.WaitName != "test.second" || r.State != text("second state") || r.Response.Value != text("second") || !r.Response.IsError {
		t.Errorf("resumption = %+v, want the second suspension with its error response", r)
	}
}

func testHistory(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	entry := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parts: []serializable.Value{text("input")}})
	step := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: entry, Parts: []serializable.Value{text("call"), text("results")}})
	s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: step, Parts: []serializable.Value{text("later")}})
	s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "other", Parts: []serializable.Value{text("other entry")}})

	var history []serializable.Value
	if err := s.do(func(ctx context.Context, c mesh.Checkpointer) error {
		var err error
		history, err = c.History(ctx, convo, step)
		return err
	}); err != nil {
		t.Fatalf("history: %v", err)
	}
	got := texts(t, history)
	want := []string{"input", "call", "results"}
	if len(got) != len(want) {
		t.Fatalf("history = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("history = %v, want %v", got, want)
		}
	}
}

func testFailure(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	entry := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent"})
	retryAt := time.Date(2026, 10, 12, 9, 30, 15, 0, time.UTC)
	failed := s.mustAdd(convo, &checkpoint.New{
		RequestID: req,
		NodeID:    "agent",
		Parent:    entry,
		Failure:   &checkpoint.Failure{Error: "overloaded", RetryAt: retryAt, Attempt: 3},
	})

	st := s.load(convo, failed)
	if st.Failure == nil {
		t.Fatal("the failure was not stored")
	}
	if st.Failure.Error != "overloaded" || !st.Failure.RetryAt.Equal(retryAt) || st.Failure.Attempt != 3 {
		t.Errorf("failure = %+v", st.Failure)
	}
}

func testCountSteps(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	entry := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent"})
	step := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: entry})
	failed := s.mustAdd(convo, &checkpoint.New{
		RequestID: req,
		NodeID:    "agent",
		Parent:    step,
		Failure:   &checkpoint.Failure{Error: "overloaded", RetryAt: time.Now(), Attempt: 1},
	})
	s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: failed})

	nested := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "helper"})
	s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "helper", Parent: nested})

	var n int
	if err := s.do(func(ctx context.Context, c mesh.Checkpointer) error {
		var err error
		n, err = c.CountSteps(ctx, convo, req)
		return err
	}); err != nil {
		t.Fatalf("count steps: %v", err)
	}
	if n != 3 {
		t.Errorf("steps = %d, want 3", n)
	}
}

func testOtherConversation(t *testing.T, s *checkpointerTest) {
	convo, req := s.store.NewRequest(t)
	other, _ := s.store.NewRequest(t)
	id := s.mustAdd(convo, &checkpoint.New{RequestID: req, NodeID: "agent", Actions: []*checkpoint.Action{toolCall("a")}})

	if err := s.do(func(ctx context.Context, c mesh.Checkpointer) error {
		_, err := c.Load(ctx, other, id)
		return err
	}); err == nil {
		t.Error("another conversation loaded the checkpoint")
	}
	if err := s.do(func(ctx context.Context, c mesh.Checkpointer) error {
		return c.AddResult(ctx, other, id, &checkpoint.Result{ActionID: "a"})
	}); err == nil {
		t.Error("another conversation added a result")
	}
	if _, err := s.add(other, &checkpoint.New{RequestID: req, NodeID: "agent", Parent: id}); err == nil {
		t.Error("another conversation added a child")
	}
	if len(s.load(convo, id).Results) != 0 || s.load(convo, id).HasChild {
		t.Error("another conversation changed the checkpoint")
	}
}
