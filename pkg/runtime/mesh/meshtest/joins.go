package meshtest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// TestRequestLock runs the tests of work that commits at once on one request.
// They need a store whose conversations lock a request while it is updated,
// and whose transactions run at once.
func TestRequestLock(t *testing.T, newStore func(t *testing.T) Store) {
	t.Run("ConcurrentJoins", func(t *testing.T) { testConcurrentJoins(t, newStore(t)) })
	t.Run("CancelDuringJoin", func(t *testing.T) { testCancelDuringJoin(t, newStore(t)) })
}

type unusedModel struct{}

func (unusedModel) ModelFor(context.Context, model.Complexity, map[string]string) model.Model {
	panic("no model is called by these tests")
}

type noTools struct{}

func (noTools) PrepareAgentContext(context.Context, conversation.Conversation, conversation.RequestID) (agentcontext.Context, error) {
	return agentcontext.Static{}, nil
}

// countingDispatcher counts the steps scheduled.
type countingDispatcher struct {
	mu    sync.Mutex
	steps int
}

func (d *countingDispatcher) Dispatch(_ context.Context, _ conversation.Conversation, _ conversation.RequestID, token checkpoint.ResumeToken, _ time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if token.IsStep() {
		d.steps++
	}
	return nil
}

func (d *countingDispatcher) stepCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.steps
}

// replyWaitName is the wait of the calls in the join tests.
const replyWaitName = "test.reply"

// resumedReplies resumes a call with its reply as its result.
type resumedReplies struct{}

func (resumedReplies) PrepareToolRequest(context.Context, *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	return nil, errors.New("the join tests only resume calls")
}

func (resumedReplies) ResumeToolRequest(_ context.Context, resume *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{Output: []any{resume.Response.Value}}), nil
}

// waitingCall is a tool call the join tests resume.
func waitingCall(id string) *checkpoint.Action {
	return &checkpoint.Action{
		ActionID:   id,
		ActionType: checkpoint.ActionTypeCallTool,
		Target:     serializable.NewMap(serializable.ObjectProperty{Key: "url", Value: text("test:" + id)}),
		Input:      serializable.NewMap(),
	}
}

type joinTest struct {
	store      Store
	mesh       *mesh.Mesh
	dispatcher *countingDispatcher
	convo      conversation.Conversation
	request    conversation.RequestID
	cp         checkpoint.ID
}

// newJoinTest makes an agent checkpoint with two calls whose replies came:
// each is due to resume.
func newJoinTest(t *testing.T, store Store) *joinTest {
	t.Helper()
	j := &joinTest{store: store, dispatcher: &countingDispatcher{}}

	var b mesh.Builder
	an := b.AddAgentNode("agent", &serializable.TMap{AdditionalProperties: optional.Of(true)},
		"test agent", "", nil, 0, noTools{})
	b.AddInput("ask", "ask", an, &mesh.ResponseDescription{
		Name:        "answer",
		Description: "Answer the question",
		MessageType: &serializable.TMap{AdditionalProperties: optional.Of(true)},
	})
	tools := externaltool.NewSchemeToolExecutor(map[string]externaltool.ToolExecutor{"test": resumedReplies{}})
	built, err := b.Build(unusedModel{}, tools, store.Checkpointer(), j.dispatcher, nil, 0, 0, 0)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	j.mesh = built

	j.convo, j.request = store.NewRequest(t)
	err = store.InTx(t.Context(), func(ctx context.Context) error {
		var err error
		j.cp, err = store.Checkpointer().AddCheckpoint(ctx, j.convo, &checkpoint.New{
			RequestID: j.request,
			NodeID:    "agent",
			Actions:   []*checkpoint.Action{waitingCall("a"), waitingCall("b")},
		})
		if err != nil {
			return err
		}
		for _, id := range []string{"a", "b"} {
			if err := store.Checkpointer().AddSuspension(ctx, j.convo, j.cp, id, replyWaitName, nil); err != nil {
				return err
			}
			if err := store.Checkpointer().AddResumeResponse(ctx, j.convo, j.cp, id, externaltool.ResumeResponse{Value: text("reply " + id)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("set up the waiting calls: %v", err)
	}
	return j
}

// work resolves and performs the resumed call actionID, ready to commit.
func (j *joinTest) work(ctx context.Context, actionID string) (mesh.Work, error) {
	var w mesh.Work
	err := j.store.InTx(ctx, func(ctx context.Context) error {
		var err error
		w, err = j.mesh.ResolveWork(ctx, j.convo, checkpoint.ToolCallToken(j.cp, actionID))
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := w.Perform(ctx); err != nil {
		return nil, err
	}
	return w, nil
}

func (j *joinTest) commit(ctx context.Context, w mesh.Work) error {
	return j.store.InTx(ctx, w.Commit)
}

// resume runs the resumed call actionID, so its result joins the node.
func (j *joinTest) resume(ctx context.Context, actionID string) error {
	w, err := j.work(ctx, actionID)
	if err != nil {
		return err
	}
	return j.commit(ctx, w)
}

// atOnce runs each fn in its own goroutine and returns their errors.
func atOnce(fns ...func() error) []error {
	errs := make([]error, len(fns))
	var wg sync.WaitGroup
	for i, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = fn()
		}()
	}
	wg.Wait()
	return errs
}

// Two resumed calls that commit at once both record their results, and the
// node is resumed once.
func testConcurrentJoins(t *testing.T, store Store) {
	j := newJoinTest(t, store)
	ctx := t.Context()
	wa, err := j.work(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	wb, err := j.work(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	errs := atOnce(
		func() error { return j.commit(ctx, wa) },
		func() error { return j.commit(ctx, wb) },
	)
	for i, err := range errs {
		if err != nil {
			t.Fatalf("resume %d: %v", i, err)
		}
	}

	var st *checkpoint.State
	if err := store.InTx(ctx, func(ctx context.Context) error {
		var err error
		st, err = store.Checkpointer().Load(ctx, j.convo, j.cp)
		return err
	}); err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(st.Results) != 2 {
		t.Errorf("results = %v, want both", st.Results)
	}
	if n := j.dispatcher.stepCount(); n != 1 {
		t.Errorf("the node was resumed %d times, want once", n)
	}
}

// A cancel and a reply that commit at once end one way or the other: the reply
// resumes the node before the cancel, or it finds the request ended.
func testCancelDuringJoin(t *testing.T, store Store) {
	j := newJoinTest(t, store)
	ctx := t.Context()
	if err := j.resume(ctx, "a"); err != nil {
		t.Fatalf("resume a: %v", err)
	}

	wb, err := j.work(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	errs := atOnce(
		func() error { return j.commit(ctx, wb) },
		func() error {
			return store.InTx(ctx, func(ctx context.Context) error {
				return j.convo.CancelRequest(ctx, j.request)
			})
		},
	)
	if errs[1] != nil {
		t.Fatalf("cancel: %v", errs[1])
	}
	switch {
	case errs[0] == nil:
		if j.dispatcher.stepCount() != 1 {
			t.Errorf("the reply committed but the node was resumed %d times", j.dispatcher.stepCount())
		}
	case errors.Is(errs[0], checkpoint.ErrNotDue):
		if j.dispatcher.stepCount() != 0 {
			t.Errorf("the reply found the request ended but the node was resumed")
		}
	default:
		t.Fatalf("resume b: %v", errs[0])
	}
}
