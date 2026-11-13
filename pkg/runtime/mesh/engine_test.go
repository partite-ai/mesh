package mesh_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	merrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

var (
	call    = modeltest.Call
	respond = modeltest.Respond
	fail    = modeltest.Fail
)

func answer(text string) []model.ModelResponsePart {
	return call("answer", "answer", serializable.ObjectProperty{Key: "text", Value: serializable.VString(text)})
}

// toolOutputs are the tool outputs a request to the model holds.
func toolOutputs(req *model.Request) []string {
	var enc outputEncoder
	for _, part := range req.Parts {
		part.EncodeMessagePart(&enc)
	}
	return enc.outputs
}

type outputEncoder struct {
	model.NullMessagePartEncoder
	outputs []string
}

func (e *outputEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	var texts []string
	for _, v := range output {
		raw, _ := serializable.AppendRawJSON(nil, v)
		texts = append(texts, string(raw))
	}
	e.outputs = append(e.outputs, fmt.Sprintf("%s:%v:%s", callID, isError, strings.Join(texts, ",")))
}

// testTools serves the test:// tools: echo replies with its input, wait
// suspends until it is resumed, and fail fails. broken fails in Perform and
// counts its commits, and two-faced suspends and replies both.
type testTools struct {
	mu        sync.Mutex
	suspended []serializable.Value
	committed int
}

func (t *testTools) PrepareToolRequest(_ context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	switch strings.TrimPrefix(req.ToolURL.Path, "/") {
	case "echo":
		return externaltool.NoCommitToolRequest(func(context.Context) (*externaltool.CallResponse, error) {
			return &externaltool.CallResponse{Output: []any{req.Input}}, nil
		}), nil
	case "wait":
		return &waitRequest{tools: t}, nil
	case "fail":
		return externaltool.NoCommitToolRequest(func(context.Context) (*externaltool.CallResponse, error) {
			return nil, errors.New("the tool broke")
		}), nil
	case "broken":
		return &brokenRequest{tools: t}, nil
	case "two-faced":
		return twoFacedRequest{}, nil
	case "image":
		return externaltool.NoCommitToolRequest(func(context.Context) (*externaltool.CallResponse, error) {
			return &externaltool.CallResponse{Output: []any{resource.NewToolMedia(assettest.New("a1", "image/png", []byte("png")), "conn", false)}}, nil
		}), nil
	}
	return nil, fmt.Errorf("no tool %s", req.ToolURL)
}

// ResumeToolRequest resumes a "wait" call with its reply as its result.
func (t *testTools) ResumeToolRequest(_ context.Context, resume *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return externaltool.FixedResponseToolRequest(&externaltool.CallResponse{Output: []any{resume.Response.Value}, IsError: resume.Response.IsError}), nil
}

func (t *testTools) tokens() []serializable.Value {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]serializable.Value(nil), t.suspended...)
}

// replyWaitName is the wait of the "wait" tool for its reply.
const replyWaitName = "test.reply"

type waitRequest struct {
	tools *testTools
}

func (r *waitRequest) Perform(context.Context) error { return nil }

func (r *waitRequest) Commit(_ context.Context, _ conversation.Request, suspend externaltool.Suspend) (externaltool.ToolCallResult, error) {
	token, result := suspend(replyWaitName, nil)
	r.tools.mu.Lock()
	r.tools.suspended = append(r.tools.suspended, token)
	r.tools.mu.Unlock()
	return result, nil
}

type brokenRequest struct {
	tools *testTools
}

func (r *brokenRequest) Perform(context.Context) error {
	return merrors.Enhanced(errors.New("write failed: ENOSPC")).WithUserMessage("The disk is full")
}

func (r *brokenRequest) Commit(context.Context, conversation.Request, externaltool.Suspend) (externaltool.ToolCallResult, error) {
	r.tools.mu.Lock()
	r.tools.committed++
	r.tools.mu.Unlock()
	return externaltool.ToolCallResultOf(&externaltool.CallResponse{Output: []any{serializable.VString("committed")}}), nil
}

func (t *testTools) commits() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.committed
}

type twoFacedRequest struct{}

func (twoFacedRequest) Perform(context.Context) error { return nil }

func (twoFacedRequest) Commit(_ context.Context, _ conversation.Request, suspend externaltool.Suspend) (externaltool.ToolCallResult, error) {
	suspend(replyWaitName, nil)
	return externaltool.ToolCallResultOf(&externaltool.CallResponse{Output: []any{serializable.VString("also a reply")}}), nil
}

type staticTools []*externaltool.Definition

func (s staticTools) PrepareAgentContext(context.Context, conversation.Conversation, conversation.RequestID) (agentcontext.Context, error) {
	return agentcontext.Static{Tools: s}, nil
}

func toolDef(name string) *externaltool.Definition {
	u, _ := url.Parse("test://tools/" + name)
	return &externaltool.Definition{
		URL:         u,
		Name:        name,
		MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{AdditionalProperties: optional.Of(true)}),
	}
}

// engine is one mesh running on the in-memory stores.
type engine struct {
	t          *testing.T
	mesh       *mesh.Mesh
	model      *modeltest.Script
	tools      *testTools
	convo      *testConversation
	dispatcher *recordingDispatcher
	runner     *inmemory.Runner
}

func newEngine(t *testing.T, maxIterations int, steps ...modeltest.Step) *engine {
	t.Helper()
	return newEngineWith(t, maxIterations, 0, 0, oneAgent, steps...)
}

// oneAgent is a mesh of one agent that answers the ask input.
func oneAgent(b *mesh.Builder, tools agentcontext.Provider) {
	an := b.AddAgentNode("agent", &serializable.TMap{AdditionalProperties: optional.Of(true)},
		"test agent", "", nil, 0, tools)
	b.AddInput("ask", "ask", an, answerResponse)
}

var answerResponse = &mesh.ResponseDescription{
	Name:        "answer",
	Description: "Answer the question",
	MessageType: &serializable.TMap{Properties: serializable.TProperties{
		{Name: "text", Type: &serializable.TString{}, Required: true},
	}},
}

// newEngineWith runs the mesh shape builds, with the limits given. tools
// serves the test:// tools.
func newEngineWith(t *testing.T, maxIterations int, maxToolFailures int, maxToolFailuresPerTool int, shape func(b *mesh.Builder, tools agentcontext.Provider), steps ...modeltest.Step) *engine {
	t.Helper()
	e := &engine{
		t:     t,
		model: modeltest.NewScript(steps...),
		tools: &testTools{},
		convo: newTestConversation(),
	}

	var b mesh.Builder
	shape(&b, staticTools{toolDef("echo"), toolDef("wait"), toolDef("fail"), toolDef("broken"), toolDef("two-faced"), toolDef("image")})

	inner := inmemory.NewDispatcher()
	e.dispatcher = &recordingDispatcher{inner: inner}
	built, err := b.Build(e.model, externaltool.NewSchemeToolExecutor(map[string]externaltool.ToolExecutor{"test": e.tools}), inmemory.NewCheckpointer(), e.dispatcher, nil, maxIterations, maxToolFailures, maxToolFailuresPerTool)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	e.mesh = built
	e.runner = inmemory.NewRunner(inner, func(context.Context, string) (conversation.Conversation, *mesh.Mesh, error) {
		return e.convo, e.mesh, nil
	})
	return e
}

func (e *engine) request(ctx context.Context) conversation.RequestID {
	e.t.Helper()
	id, err := e.mesh.Request(ctx, e.convo, "ask", serializable.NewMap(
		serializable.ObjectProperty{Key: "question", Value: serializable.VString("hello?")},
	))
	if err != nil {
		e.t.Fatalf("Request: %v", err)
	}
	return id
}

// recordingDispatcher keeps every token it schedules.
type recordingDispatcher struct {
	inner  *inmemory.Dispatcher
	mu     sync.Mutex
	tokens []checkpoint.ResumeToken
}

func (d *recordingDispatcher) Dispatch(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, token checkpoint.ResumeToken, notBefore time.Time) error {
	d.mu.Lock()
	d.tokens = append(d.tokens, token)
	d.mu.Unlock()
	return d.inner.Dispatch(ctx, convo, requestID, token, notBefore)
}

func (d *recordingDispatcher) last() checkpoint.ResumeToken {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.tokens[len(d.tokens)-1]
}

// A request whose agent calls a tool gets the tool's output on the next call
// to the model, and its answer is the request's response.
func TestARequestIsAnsweredThroughAToolCall(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0,
		respond(call("c1", "echo", serializable.ObjectProperty{Key: "said", Value: serializable.VString("hi")})),
		respond(answer("done")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)

	if got := e.convo.response(id); got != `{"text":"done"}` {
		t.Fatalf("response = %s", got)
	}
	if e.model.Calls() != 2 {
		t.Fatalf("the model was called %d times, want 2", e.model.Calls())
	}
	outputs := toolOutputs(e.model.Requests()[1])
	if len(outputs) != 1 || outputs[0] != `c1:false:{"said":"hi"}` {
		t.Errorf("the second call saw tool outputs %v", outputs)
	}
}

// renderedContent returns, for each tool output that refers to a resource, the
// content an encoder renders there.
func renderedContent(req *model.Request) []string {
	var enc contentEncoder
	for _, part := range req.Parts {
		part.EncodeMessagePart(&enc)
	}
	return enc.contents
}

type contentEncoder struct {
	model.NullMessagePartEncoder
	resources *model.Resources
	contents  []string
}

func (e *contentEncoder) EncodeResources(resources *model.Resources) {
	e.resources = resources
}

func (e *contentEncoder) EncodeToolOutput(_ string, output []serializable.Value, _ bool) {
	for _, value := range output {
		if ref, ok := value.(serializable.VReference); ok && ref.Type() == resource.ReferenceType {
			if instruction, err := e.resources.RenderInstruction(ref.ID(), model.ResourceLocationToolResult); err == nil && instruction.Content != nil {
				e.contents = append(e.contents, string(instruction.Content))
			}
		}
	}
}

// An image a tool returned enters the conversation as a resource, and its
// content is rendered in the tool result on every later call, read again for
// each from the conversation.
func TestAToolsImageIsRenderedInItsResult(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0,
		respond(call("c1", "image")),
		respond(call("c2", "echo")),
		respond(answer("done")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)

	if got := e.convo.response(id); got != `{"text":"done"}` {
		t.Fatalf("response = %s", got)
	}
	if outputs := toolOutputs(e.model.Requests()[1]); len(outputs) != 1 || outputs[0] != `c1:false:{"$ref":"resource://r1"}` {
		t.Errorf("the second call saw tool outputs %v", outputs)
	}
	for i, req := range e.model.Requests()[1:] {
		if got := renderedContent(req); len(got) != 1 || got[0] != "png" {
			t.Errorf("call %d rendered %q, want the image once", i+2, got)
		}
	}
}

// A tool that fails is reported to the agent as an error, and the run continues.
func TestAToolThatFailsIsReportedToTheAgent(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0,
		respond(call("c1", "fail")),
		respond(answer("gave up")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)

	if got := e.convo.response(id); got != `{"text":"gave up"}` {
		t.Fatalf("response = %s", got)
	}
	outputs := toolOutputs(e.model.Requests()[1])
	if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "c1:true:") {
		t.Errorf("the second call saw tool outputs %v", outputs)
	}
}

// A tool that suspends waits until it is resumed, then continues with the
// response, and a second response does nothing.
func TestASuspendedToolCallIsResumedOnce(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0,
		respond(call("c1", "wait")),
		respond(answer("resumed")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)

	if e.convo.ended(id) {
		t.Fatal("the request ended while its tool call waited")
	}
	tokens := e.tools.tokens()
	if len(tokens) != 1 {
		t.Fatalf("the tool suspended %d times, want once", len(tokens))
	}
	token, err := checkpoint.ResumeTokenFrom(tokens[0])
	if err != nil {
		t.Fatalf("ResumeTokenFrom: %v", err)
	}

	err = e.mesh.Resume(ctx, e.convo, token, externaltool.ResumeResponse{Value: serializable.VString("reply")})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	e.runner.Drain(ctx)
	if got := e.convo.response(id); got != `{"text":"resumed"}` {
		t.Fatalf("response = %s", got)
	}

	err = e.mesh.Resume(ctx, e.convo, token, externaltool.ResumeResponse{Value: serializable.VString("again")})
	if !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("a second Resume = %v, want ErrNotDue", err)
	}
	if e.model.Calls() != 2 {
		t.Errorf("the model was called %d times, want 2", e.model.Calls())
	}
}

// A suspended call's token cannot make the call run again.
func TestAResumeTokenDoesNotRunTheCallAgain(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0, respond(call("c1", "wait")))
	e.request(ctx)
	e.runner.Drain(ctx)

	token, err := checkpoint.ResumeTokenFrom(e.tools.tokens()[0])
	if err != nil {
		t.Fatalf("ResumeTokenFrom: %v", err)
	}
	if _, err := e.mesh.ResolveWork(ctx, e.convo, token); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("ResolveWork of a resume token = %v, want ErrNotDue", err)
	}
}

// Two workers that take the same step both call the model, but only the first
// to commit is kept.
func TestTheFirstCommitOfAStepWins(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0,
		respond(answer("first")),
		respond(answer("second")),
	)
	e.mesh.Request(ctx, e.convo, "ask", serializable.NewMap())
	token := e.dispatcher.last()

	w1, err := e.mesh.ResolveWork(ctx, e.convo, token)
	if err != nil {
		t.Fatalf("ResolveWork: %v", err)
	}
	w2, err := e.mesh.ResolveWork(ctx, e.convo, token)
	if err != nil {
		t.Fatalf("ResolveWork: %v", err)
	}
	if err := w1.Perform(ctx); err != nil {
		t.Fatalf("Perform: %v", err)
	}
	if err := w2.Perform(ctx); err != nil {
		t.Fatalf("Perform: %v", err)
	}
	if err := w1.Commit(ctx); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if err := w2.Commit(ctx); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("the second Commit = %v, want ErrNotDue", err)
	}
	if _, err := e.mesh.ResolveWork(ctx, e.convo, token); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("ResolveWork after the commit = %v, want ErrNotDue", err)
	}
}

// A request cancelled while a step runs keeps nothing the step did.
func TestCancelDuringAStepDropsItsResult(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0, respond(call("c1", "echo")))
	id := e.request(ctx)
	token := e.dispatcher.last()

	w, err := e.mesh.ResolveWork(ctx, e.convo, token)
	if err != nil {
		t.Fatalf("ResolveWork: %v", err)
	}
	if err := w.Perform(ctx); err != nil {
		t.Fatalf("Perform: %v", err)
	}
	if err := e.convo.CancelRequest(ctx, id); err != nil {
		t.Fatalf("CancelRequest: %v", err)
	}
	if err := w.Commit(ctx); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("Commit after cancel = %v, want ErrNotDue", err)
	}
	e.runner.Drain(ctx)
	if e.model.Calls() != 1 {
		t.Errorf("the model was called %d times after the cancel, want only the one in flight", e.model.Calls())
	}
}

// A model error that is transient is retried after the time the provider
// gave, or after a backoff that doubles, for as long as the request runs.
func TestTransientModelErrorsAreRetriedWithBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		transient := model.NewProviderError(errors.New("overloaded"))
		start := time.Now()
		e := newEngine(t, 0,
			fail(transient),
			fail(transient),
			fail(transient),
			fail(model.NewRateLimitError(errors.New("slow down"), start.Add(30*time.Second))),
			respond(answer("finally")),
		)
		id := e.request(ctx)
		e.runner.Drain(ctx)

		if got := e.convo.response(id); got != `{"text":"finally"}` {
			t.Fatalf("response = %s", got)
		}
		// 1s, 2s and 4s of backoff, then the provider's own retry time.
		if elapsed := time.Since(start); elapsed < 30*time.Second || elapsed > 31*time.Second {
			t.Errorf("the request took %s, want 30s", elapsed)
		}
	})
}

// notReadyTools reports its tools not ready the first notReady times they are
// listed.
type notReadyTools struct {
	mu       sync.Mutex
	notReady int
}

func (p *notReadyTools) PrepareAgentContext(context.Context, conversation.Conversation, conversation.RequestID) (agentcontext.Context, error) {
	return p, nil
}

func (p *notReadyTools) ToolDefinitions(context.Context) ([]*externaltool.Definition, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.notReady > 0 {
		p.notReady--
		return nil, fmt.Errorf("failed to start a transport: %w", externaltool.ErrToolsNotReady)
	}
	return []*externaltool.Definition{toolDef("echo")}, nil
}

func (p *notReadyTools) ContextParts(context.Context, serializable.Value) ([]model.MessagePart, error) {
	return nil, nil
}

// A step whose tools are not ready yet is tried again after a backoff that
// doubles, instead of waiting for them or failing the request.
func TestAStepWhoseToolsAreNotReadyIsRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		start := time.Now()
		e := newEngineWith(t, 0, 0, 0, func(b *mesh.Builder, _ agentcontext.Provider) {
			oneAgent(b, &notReadyTools{notReady: 3})
		}, respond(answer("ready")))
		id := e.request(ctx)
		e.runner.Drain(ctx)

		if got := e.convo.response(id); got != `{"text":"ready"}` {
			t.Fatalf("response = %s, error = %q", got, e.convo.errorOf(id))
		}
		if e.model.Calls() != 1 {
			t.Errorf("the model was called %d times, want 1", e.model.Calls())
		}
		// 1s, 2s and 4s of backoff.
		if elapsed := time.Since(start); elapsed < 7*time.Second || elapsed > 8*time.Second {
			t.Errorf("the request took %s, want 7s", elapsed)
		}
	})
}

// A model error that is not transient ends the request.
func TestAPermanentModelErrorEndsTheRequest(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0, fail(errors.New("bad request")))
	id := e.request(ctx)
	e.runner.Drain(ctx)
	if got := e.convo.errorOf(id); !strings.Contains(got, "bad request") {
		t.Fatalf("error = %q", got)
	}
}

// The calls a request makes to its model are counted from its checkpoints,
// and a request that would exceed the limit ends with an error.
func TestTheIterationLimitEndsARequest(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 1,
		respond(call("c1", "echo")),
		respond(answer("too late")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)
	if got := e.convo.errorOf(id); !strings.Contains(got, "max iterations exceeded") {
		t.Fatalf("error = %q", got)
	}
	if e.model.Calls() != 1 {
		t.Errorf("the model was called %d times, want 1", e.model.Calls())
	}
}

// A request whose calls to one tool fail more often than the limit for one
// tool ends with an error before the next call to the model.
func TestThePerToolFailureLimitEndsARequest(t *testing.T) {
	ctx := context.Background()
	e := newEngineWith(t, 0, 0, 2, oneAgent,
		respond(call("c1", "fail")),
		respond(call("c2", "echo")),
		respond(call("c3", "fail")),
		respond(call("c4", "fail")),
		respond(answer("too late")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)
	if got := e.convo.errorOf(id); !strings.Contains(got, "tool fail failed 3 times") {
		t.Fatalf("error = %q", got)
	}
	if e.model.Calls() != 4 {
		t.Errorf("the model was called %d times, want 4", e.model.Calls())
	}
}

// A request whose tool calls fail more often than the limit in all ends with
// an error, counting calls to tools that don't exist. Calls that succeed are
// not counted.
func TestTheToolFailureLimitEndsARequest(t *testing.T) {
	ctx := context.Background()
	e := newEngineWith(t, 0, 2, 0, oneAgent,
		respond(call("c1", "echo")),
		respond(call("c2", "fail")),
		respond(call("c3", "echo")),
		respond(call("c4", "no-such-tool")),
		respond(call("c5", "broken")),
		respond(answer("too late")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)
	if got := e.convo.errorOf(id); !strings.Contains(got, "tool calls failed 3 times") {
		t.Fatalf("error = %q", got)
	}
	if e.model.Calls() != 5 {
		t.Errorf("the model was called %d times, want 5", e.model.Calls())
	}
}

// A request whose tool calls fail no more often than the limits is answered.
func TestToolFailuresUnderTheLimitsAreAllowed(t *testing.T) {
	ctx := context.Background()
	e := newEngineWith(t, 0, 2, 2, oneAgent,
		respond(call("c1", "fail")),
		respond(call("c2", "fail")),
		respond(answer("done")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)
	if got := e.convo.errorOf(id); got != "" {
		t.Fatalf("error = %q", got)
	}
}

// A tool that fails in Perform is reported to the agent with the message it
// carries for the user, and its Commit does not run.
func TestAFailedPerformDoesNotCommitTheCall(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0,
		respond(call("c1", "broken")),
		respond(answer("sorry")),
	)
	e.request(ctx)
	e.runner.Drain(ctx)

	outputs := toolOutputs(e.model.Requests()[1])
	if len(outputs) != 1 || outputs[0] != `c1:true:"The disk is full"` {
		t.Errorf("the second call saw tool outputs %v", outputs)
	}
	if e.tools.commits() != 0 {
		t.Errorf("the failed call was committed %d times", e.tools.commits())
	}
}

// A tool that suspends and also returns a reply fails to commit, and the call
// stays due.
func TestACallThatSuspendsAndRepliesFailsToCommit(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0, respond(call("c1", "two-faced")))
	e.request(ctx)

	if err := runWork(t, e, e.dispatcher.last()); err != nil {
		t.Fatalf("step: %v", err)
	}
	callToken := e.dispatcher.last()
	if callToken.IsStep() {
		t.Fatal("the step scheduled no tool call")
	}
	if err := runWork(t, e, callToken); err == nil || !strings.Contains(err.Error(), "suspended but returned a reply") {
		t.Fatalf("commit = %v, want it to fail", err)
	}
	if _, err := e.mesh.ResolveWork(ctx, e.convo, callToken); err != nil {
		t.Errorf("the call is no longer due: %v", err)
	}
}

// runWork resolves, performs and commits one piece of work, and returns what
// Commit returned.
func runWork(t *testing.T, e *engine, token checkpoint.ResumeToken) error {
	t.Helper()
	ctx := context.Background()
	w, err := e.mesh.ResolveWork(ctx, e.convo, token)
	if err != nil {
		t.Fatalf("ResolveWork: %v", err)
	}
	_ = w.Perform(ctx)
	return w.Commit(ctx)
}

// The agent is not called again until every call of a step has a result,
// including one that waits for a reply.
func TestAJoinWaitsForASuspendedCall(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0,
		respond(append(call("c1", "echo"), call("c2", "wait")...)),
		respond(answer("both")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)
	if e.model.Calls() != 1 {
		t.Fatalf("the model was called %d times before the reply, want 1", e.model.Calls())
	}

	token, err := checkpoint.ResumeTokenFrom(e.tools.tokens()[0])
	if err != nil {
		t.Fatalf("ResumeTokenFrom: %v", err)
	}
	if err := e.mesh.Resume(ctx, e.convo, token, externaltool.ResumeResponse{Value: serializable.VString("late")}); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	e.runner.Drain(ctx)

	if got := e.convo.response(id); got != `{"text":"both"}` {
		t.Fatalf("response = %s", got)
	}
	outputs := toolOutputs(e.model.Requests()[1])
	if len(outputs) != 2 || !strings.HasPrefix(outputs[0], "c1:false:") || outputs[1] != `c2:false:"late"` {
		t.Errorf("the second call saw tool outputs %v", outputs)
	}
}

// A token names a checkpoint of one conversation. Another conversation cannot
// run its work or resume its call.
func TestATokenOfAnotherConversationIsRejected(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0, respond(call("c1", "wait")))
	e.request(ctx)
	step := e.dispatcher.last()
	other := newTestConversation()
	other.id = "other"

	if _, err := e.mesh.ResolveWork(ctx, other, step); err == nil {
		t.Error("another conversation resolved the step")
	}
	e.runner.Drain(ctx)

	token, err := checkpoint.ResumeTokenFrom(e.tools.tokens()[0])
	if err != nil {
		t.Fatalf("ResumeTokenFrom: %v", err)
	}
	if err := e.mesh.Resume(ctx, other, token, externaltool.ResumeResponse{Value: serializable.VString("reply")}); err == nil {
		t.Error("another conversation resumed the call")
	}
}

// helperResponse is what the helper agent answers its caller with.
var helperResponse = &mesh.ResponseDescription{
	Name:        "helper_answer",
	Description: "Answer the caller",
	MessageType: &serializable.TMap{Properties: serializable.TProperties{
		{Name: "text", Type: &serializable.TString{}, Required: true},
	}},
}

// An agent that asks another agent waits for its answer, and gets it as the
// output of the call.
func TestASubAgentAnswersItsCaller(t *testing.T) {
	ctx := context.Background()
	e := newEngineWith(t, 0, 0, 0, func(b *mesh.Builder, tools agentcontext.Provider) {
		anyInput := &serializable.TMap{AdditionalProperties: optional.Of(true)}
		agent := b.AddAgentNode("agent", anyInput, "test agent", "", nil, 0, tools)
		helper := b.AddAgentNode("helper", anyInput, "helper agent", "", nil, 0, tools)
		agent.AddResponseLink("to-helper", "ask_helper", "Ask the helper", helper, helperResponse)
		b.AddInput("ask", "ask", agent, answerResponse)
	},
		respond(call("c1", "ask_helper", serializable.ObjectProperty{Key: "q", Value: serializable.VString("6*7?")})),
		respond(call("h1", "helper_answer", serializable.ObjectProperty{Key: "text", Value: serializable.VString("42")})),
		respond(answer("it is 42")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)

	if got := e.convo.response(id); got != `{"text":"it is 42"}` {
		t.Fatalf("response = %s", got)
	}
	outputs := toolOutputs(e.model.Requests()[2])
	if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "c1:false:") || !strings.Contains(outputs[0], "42") {
		t.Errorf("the agent saw the helper's answer as %v", outputs)
	}
}

// A transfer hands the request to another agent, which answers it.
func TestATransferHandsTheRequestToAnotherAgent(t *testing.T) {
	ctx := context.Background()
	e := newEngineWith(t, 0, 0, 0, func(b *mesh.Builder, tools agentcontext.Provider) {
		anyInput := &serializable.TMap{AdditionalProperties: optional.Of(true)}
		agent := b.AddAgentNode("agent", anyInput, "test agent", "", nil, 0, tools)
		closer := b.AddAgentNode("closer", anyInput, "closing agent", "", nil, 0, tools)
		agent.AddTransferLink("to-closer", "hand_off", "Hand the request off", closer)
		b.AddInput("ask", "ask", agent, answerResponse)
	},
		respond(call("c1", "hand_off", serializable.ObjectProperty{Key: "note", Value: serializable.VString("yours")})),
		respond(answer("closed")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)

	if got := e.convo.response(id); got != `{"text":"closed"}` {
		t.Fatalf("response = %s", got)
	}
	if e.model.Calls() != 2 {
		t.Errorf("the model was called %d times, want 2", e.model.Calls())
	}
}

// An answer whose citation names nothing in the history is not taken. The
// model is told why and asked again.
func TestABadCitationIsSentBackToTheModel(t *testing.T) {
	ctx := context.Background()
	grounded := &mesh.ResponseDescription{
		Name:        "answer",
		Description: "Answer the question",
		MessageType: &serializable.TMap{Properties: serializable.TProperties{{
			Name:                   "text",
			Type:                   &serializable.TString{},
			Required:               true,
			GroundingConfiguration: &serializable.GroundingConfiguration{Enabled: true},
		}}},
	}
	e := newEngineWith(t, 0, 0, 0, func(b *mesh.Builder, tools agentcontext.Provider) {
		an := b.AddAgentNode("agent", &serializable.TMap{AdditionalProperties: optional.Of(true)},
			"test agent", "", nil, 0, tools)
		b.AddInput("ask", "ask", an, grounded)
	},
		respond(answer(`it is <citation tool_call_id="nope">42</citation>`)),
		respond(answer("I do not know")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)

	if got := e.convo.response(id); got != `{"text":"I do not know"}` {
		t.Fatalf("response = %s", got)
	}
	outputs := toolOutputs(e.model.Requests()[1])
	if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "answer:true:") || !strings.Contains(outputs[0], "invalid citation") {
		t.Errorf("the second call saw tool outputs %v", outputs)
	}
}

// uncomparableError can't be compared with ==, like the Google SDK's APIError.
type uncomparableError struct {
	details []string
}

func (e uncomparableError) Error() string { return "the key was refused" }

// A model error of a type that can't be compared ends the request with that
// error.
func TestAnUncomparableModelErrorEndsTheRequest(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t, 0, fail(uncomparableError{details: []string{"API key not valid"}}))
	id := e.request(ctx)
	e.runner.Drain(ctx)
	if got := e.convo.errorOf(id); !strings.Contains(got, "the key was refused") {
		t.Fatalf("error = %q", got)
	}
}

// testConversation is a conversation held in memory.
type testConversation struct {
	id        string
	mu        sync.Mutex
	next      int
	outputs   map[conversation.RequestID][]conversation.RequestOutput
	endedBy   map[conversation.RequestID]bool
	resources []resource.Handle
}

func newTestConversation() *testConversation {
	return &testConversation{
		id:      "test",
		outputs: make(map[conversation.RequestID][]conversation.RequestOutput),
		endedBy: make(map[conversation.RequestID]bool),
	}
}

func (c *testConversation) ended(id conversation.RequestID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.endedBy[id]
}

func (c *testConversation) outputOf(id conversation.RequestID, kind conversation.RequestOutputType) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, out := range c.outputs[id] {
		if out.OutputType == kind {
			raw, _ := serializable.AppendRawJSON(nil, out.Data)
			return string(raw)
		}
	}
	return ""
}

func (c *testConversation) response(id conversation.RequestID) string {
	return c.outputOf(id, conversation.RequestOutputTypeResponse)
}

func (c *testConversation) errorOf(id conversation.RequestID) string {
	return c.outputOf(id, conversation.RequestOutputTypeError)
}

func (c *testConversation) ID() string { return c.id }

func (c *testConversation) AddRequest(context.Context, string, serializable.Value, ...conversation.RequestOption) (conversation.RequestID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	return conversation.RequestID(fmt.Sprintf("req-%d", c.next)), nil
}

func (c *testConversation) RequestActive(_ context.Context, id conversation.RequestID) (bool, error) {
	return !c.ended(id), nil
}

func (c *testConversation) UpdateRequest(ctx context.Context, id conversation.RequestID, updater conversation.RequestUpdater) error {
	if c.ended(id) {
		return conversation.ErrRequestNotActive
	}
	return updater(ctx, &testRequest{convo: c, id: id})
}

func (c *testConversation) CancelRequest(ctx context.Context, id conversation.RequestID) error {
	return c.UpdateRequest(ctx, id, func(ctx context.Context, req conversation.Request) error {
		return req.(*testRequest).add(conversation.RequestOutputTypeCancelled, serializable.VString("cancelled"))
	})
}

func (c *testConversation) FailRequest(ctx context.Context, id conversation.RequestID, cause error) error {
	return c.UpdateRequest(ctx, id, func(ctx context.Context, req conversation.Request) error {
		return req.AddError(ctx, serializable.VString(cause.Error()))
	})
}

func (c *testConversation) GetRequestOutputs(context.Context, conversation.RequestID, ...conversation.GetRequestOutputsOption) iter.Seq2[conversation.RequestOutput, error] {
	return func(func(conversation.RequestOutput, error) bool) {}
}

func (c *testConversation) GetRequestOutput(context.Context, conversation.RequestID, conversation.RequestOutputID) (conversation.RequestOutput, error) {
	return conversation.RequestOutput{}, errors.New("not implemented")
}

func (c *testConversation) Tags() []*conversation.Tag { return nil }
func (c *testConversation) TracingEnabled() bool      { return false }

func (c *testConversation) RequestTags(context.Context, conversation.RequestID) ([]*conversation.Tag, error) {
	return nil, nil
}

func (c *testConversation) AddResource(_ context.Context, r resource.Resource) (resource.Handle, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := resource.NewHandle(fmt.Sprintf("r%d", len(c.resources)+1), r)
	c.resources = append(c.resources, h)
	return h, nil
}

func (c *testConversation) Resources(context.Context) ([]resource.Handle, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]resource.Handle(nil), c.resources...), nil
}

func (c *testConversation) ResourcesByHandle(_ context.Context, handles ...string) ([]resource.Handle, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return resource.FindAll(c.resources, handles...), nil
}

func (c *testConversation) HasResources(context.Context) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.resources) > 0, nil
}

func (c *testConversation) ResourceArgumentMediaTypes(context.Context) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return resource.ArgumentMediaTypes(c.resources), nil
}

func (c *testConversation) GetAttachment(context.Context, string) (serializable.Value, error) {
	return nil, nil
}

func (c *testConversation) UpdateAttachment(context.Context, string, conversation.AttachmentUpdater) error {
	return errors.New("not implemented")
}

type testRequest struct {
	convo *testConversation
	id    conversation.RequestID
}

func (r *testRequest) add(kind conversation.RequestOutputType, data serializable.Value) error {
	r.convo.mu.Lock()
	defer r.convo.mu.Unlock()
	r.convo.outputs[r.id] = append(r.convo.outputs[r.id], conversation.RequestOutput{OutputType: kind, Data: data})
	switch kind {
	case conversation.RequestOutputTypeResponse, conversation.RequestOutputTypeError, conversation.RequestOutputTypeCancelled:
		r.convo.endedBy[r.id] = true
	}
	return nil
}

func (r *testRequest) ID() conversation.RequestID { return r.id }
func (r *testRequest) Tags() []*conversation.Tag  { return nil }
func (r *testRequest) AddTask(_ context.Context, data serializable.Value, _ serializable.Value) error {
	return r.add(conversation.RequestOutputTypeTask, data)
}
func (r *testRequest) AddTaskResponse(_ context.Context, data serializable.Value, _ conversation.RequestOutputID) error {
	return r.add(conversation.RequestOutputTypeTaskResponse, data)
}
func (r *testRequest) AddMessage(_ context.Context, data serializable.Value) error {
	return r.add(conversation.RequestOutputTypeMessage, data)
}
func (r *testRequest) AddThinking(_ context.Context, data serializable.Value) error {
	return r.add(conversation.RequestOutputTypeThinking, data)
}
func (r *testRequest) AddResponse(_ context.Context, data serializable.Value) error {
	return r.add(conversation.RequestOutputTypeResponse, data)
}
func (r *testRequest) AddError(_ context.Context, data serializable.Value) error {
	return r.add(conversation.RequestOutputTypeError, data)
}

type refusingHook struct {
	refusal error
	heard   []conversation.RequestID
}

func (h *refusingHook) OnRequestStarting(_ context.Context, _ conversation.Conversation, requestID conversation.RequestID) error {
	h.heard = append(h.heard, requestID)
	return h.refusal
}

// A hook hears of each request as it starts, and its error refuses the request
// before it runs.
func TestAHookCanRefuseARequestAsItStarts(t *testing.T) {
	ctx := context.Background()
	hook := &refusingHook{refusal: errors.New("the organization is held")}
	var b mesh.Builder
	an := b.AddAgentNode("agent", &serializable.TMap{AdditionalProperties: optional.Of(true)},
		"test agent", "", nil, 0, staticTools{})
	b.AddInput("ask", "ask", an, answerResponse)
	dispatcher := &recordingDispatcher{inner: inmemory.NewDispatcher()}
	m, err := b.Build(modeltest.NewScript(), externaltool.NewSchemeToolExecutor(nil), inmemory.NewCheckpointer(), dispatcher, []eventhooks.EventHook{hook}, 0, 0, 0)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	_, err = m.Request(ctx, newTestConversation(), "ask", serializable.NewMap())
	if err != hook.refusal {
		t.Fatalf("Request returned %v, want the hook's refusal", err)
	}
	if len(hook.heard) != 1 || hook.heard[0] == "" {
		t.Errorf("the hook heard of requests %v", hook.heard)
	}
	if len(dispatcher.tokens) != 0 {
		t.Errorf("a refused request scheduled %d steps", len(dispatcher.tokens))
	}

	hook.refusal = nil
	if _, err := m.Request(ctx, newTestConversation(), "ask", serializable.NewMap()); err != nil {
		t.Fatalf("Request: %v", err)
	}
	if len(dispatcher.tokens) != 1 {
		t.Errorf("an admitted request scheduled %d steps, want 1", len(dispatcher.tokens))
	}
}

// An agent with two tools of one name is misconfigured, and its request fails
// before the model is called.
func TestARequestFailsWhenTwoToolsHaveOneName(t *testing.T) {
	ctx := context.Background()
	fail := toolDef("fail")
	fail.Name = "echo"
	e := newEngineWith(t, 0, 0, 0, func(b *mesh.Builder, _ agentcontext.Provider) {
		oneAgent(b, staticTools{toolDef("echo"), fail})
	},
		respond(answer("done")),
	)
	id := e.request(ctx)
	e.runner.Drain(ctx)

	if got := e.convo.errorOf(id); !strings.Contains(got, `more than one tool named \"echo\"`) {
		t.Errorf("the request failed with %q", got)
	}
	if e.model.Calls() != 0 {
		t.Errorf("the model was called %d times", e.model.Calls())
	}
}

// An input makes a reference only where its type says one can be. Elsewhere an
// object with a "$ref" key is data, kept as it was sent.
func TestAnInputMakesReferencesOnlyWhereItsTypeSaysSo(t *testing.T) {
	var b mesh.Builder
	an := b.AddAgentNode("agent", &serializable.TMap{
		Properties:           serializable.TProperties{{Name: "file", Type: &serializable.TReference{}}},
		AdditionalProperties: optional.Of(true),
	}, "test agent", "", nil, 0, staticTools{})
	b.AddInput("ask", "ask", an, answerResponse)
	m, err := b.Build(modeltest.NewScript(), externaltool.NewSchemeToolExecutor(nil), inmemory.NewCheckpointer(), inmemory.NewDispatcher(), nil, 0, 0, 0)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	read, err := serializable.ReadRawJSON(strings.NewReader(`{"file":{"$ref":"resource://r1"},"schema":{"$ref":"resource://r2"}}`))
	if err != nil {
		t.Fatal(err)
	}
	checked, err := m.CheckInput("ask", read.(serializable.VMap))
	if err != nil {
		t.Fatalf("CheckInput: %v", err)
	}
	if file, _ := serializable.GetMapValue[serializable.VReference](checked, "file"); file == nil || file.ID() != "r1" {
		t.Errorf("file is %#v, want the reference r1", file)
	}
	if schema, _ := serializable.GetMapValue[serializable.VMap](checked, "schema"); schema == nil {
		t.Errorf("schema is not kept as a map: %#v", checked)
	}

	notARef, _ := serializable.ReadRawJSON(strings.NewReader(`{"file":{"$ref":"resource://r1","description":"x"}}`))
	if _, err := m.CheckInput("ask", notARef.(serializable.VMap)); err == nil {
		t.Error("an object with $ref and other keys was taken as a reference")
	}
}
