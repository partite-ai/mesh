package main

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

var registerStdlibOnce sync.Once

// overloadedModel fails every call with an error that is retried.
type overloadedModel struct {
	model.RendersAllResourceContent
	mu    sync.Mutex
	calls int
}

func (m *overloadedModel) ModelFor(context.Context, model.Complexity, map[string]string) model.Model {
	return m
}

func (m *overloadedModel) CountTokens(context.Context, []model.MessagePart) (int, error) {
	return 0, nil
}

func (m *overloadedModel) HandleRequest(context.Context, *model.Request) ([]model.ModelResponsePart, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	return nil, model.NewProviderError(errors.New("overloaded"))
}

func (m *overloadedModel) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

type noTools struct{}

func (noTools) PrepareAgentContext(context.Context, conversation.Conversation, conversation.RequestID) (agentcontext.Context, error) {
	return agentcontext.Static{}, nil
}

// meshProvider finds the one conversation of a test. It fails while failing
// is set.
type meshProvider struct {
	mu      sync.Mutex
	convo   *runtime.Conversation
	mesh    *mesh.Mesh
	failing bool
}

func (p *meshProvider) GetConversationMesh(context.Context, string) (conversation.Conversation, *mesh.Mesh, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failing {
		return nil, nil, errors.New("the mesh could not be loaded")
	}
	return p.convo, p.mesh, nil
}

func (p *meshProvider) setFailing(failing bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failing = failing
}

type workerTest struct {
	t        *testing.T
	db       *tx.DB
	store    *runtime.ConversationStore
	model    *overloadedModel
	provider *meshProvider
	worker   *workItemWorker
	request  conversation.RequestID
}

// newWorkerTest makes a conversation whose mesh has one agent on a model whose
// every call is refused as overloaded, and sends it a request. The request
// schedules the agent's first step.
func newWorkerTest(t *testing.T) *workerTest {
	t.Helper()
	overloaded := &overloadedModel{}
	w := newWorkerTestWith(t, overloaded, noTools{}, externaltool.NewSchemeToolExecutor(nil))
	w.model = overloaded
	return w
}

// newWorkerTestWith is newWorkerTest with the agent's models, the tools it is
// given and the executor of its tool calls.
func newWorkerTestWith(t *testing.T, models model.Set, tools agentcontext.Provider, executor externaltool.ToolExecutor) *workerTest {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/conv.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	migrator.Close()

	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize: 4,
		PrepareConn: pkgsqlite.InitConnection(
			pkgsqlite.ConfigureConnection,
			pkgsqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	db := tx.NewDB(txp)
	store := runtime.NewConversationStore(db, txp.ChangeNotifier(), nil)

	w := &workerTest{t: t, db: db, store: store}

	var b mesh.Builder
	an := b.AddAgentNode("agent", &serializable.TMap{AdditionalProperties: optional.Of(true)},
		"test agent", "", nil, 0, tools)
	b.AddInput("ask", "ask", an, &mesh.ResponseDescription{
		Name:        "answer",
		Description: "Answer the question",
		MessageType: &serializable.TMap{AdditionalProperties: optional.Of(true)},
	})
	built, err := b.Build(models, executor, store.Checkpointer(), store.WorkItemDispatcher(), nil, 0, 0, 0)
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	ctx := t.Context()
	convo, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return store.NewConversation(ctx, "mesh-1", "v1")
	})
	if err != nil {
		t.Fatalf("new conversation: %v", err)
	}
	w.provider = &meshProvider{convo: convo, mesh: built}
	w.request, err = tx.DoTx(ctx, db, nil, func(ctx context.Context) (conversation.RequestID, error) {
		return built.Request(ctx, convo, "ask", serializable.NewMap(
			serializable.ObjectProperty{Key: "question", Value: serializable.VString("hello?")},
		))
	})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	w.worker = newWorkItemWorker(db, store.WorkItems(), store, w.provider, txp.ChangeNotifier(), 1)
	return w
}

// runOne takes the next item that is due and runs it. It reports false when
// none is due.
func (w *workerTest) runOne() bool {
	w.t.Helper()
	item, _, err := w.worker.take(w.t.Context(), nil)
	if err != nil {
		w.t.Fatalf("take: %v", err)
	}
	if item == nil {
		return false
	}
	w.worker.run(w.t.Context(), item)
	return true
}

// items counts the work items, due or not.
func (w *workerTest) items() int {
	w.t.Helper()
	items, err := tx.DoTx(w.t.Context(), w.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.WorkItem, error) {
		return w.store.WorkItems().ListWorkItems(ctx, 1000)
	})
	if err != nil {
		w.t.Fatalf("count items: %v", err)
	}
	return len(items)
}

// lastOutput is the data of the request's last output, as JSON.
func (w *workerTest) lastOutput() string {
	w.t.Helper()
	var last serializable.Value
	for output, err := range w.provider.convo.GetRequestOutputs(w.t.Context(), w.request,
		conversation.GetRequestOutputsOptionNonBlocking{}, runtime.LoadInNewTx(w.db)) {
		if err != nil {
			w.t.Fatalf("outputs: %v", err)
		}
		last = output.Data
	}
	raw, _ := serializable.AppendRawJSON(nil, last)
	return string(raw)
}

func (w *workerTest) outputs() []conversation.RequestOutputType {
	w.t.Helper()
	var types []conversation.RequestOutputType
	for output, err := range w.provider.convo.GetRequestOutputs(w.t.Context(), w.request,
		conversation.GetRequestOutputsOptionNonBlocking{}, runtime.LoadInNewTx(w.db)) {
		if err != nil {
			w.t.Fatalf("outputs: %v", err)
		}
		types = append(types, output.OutputType)
	}
	return types
}

// A step whose model call fails commits the failure and the retry it
// schedules, and the item it ran is deleted with them.
func TestWorkerCommitsTheRetryOfAFailedStep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorkerTest(t)
		if !w.runOne() {
			t.Fatal("the request scheduled no work")
		}
		if w.model.callCount() != 1 {
			t.Fatalf("the model was called %d times, want 1", w.model.callCount())
		}
		if w.runOne() {
			t.Fatal("the retry ran before it was due")
		}

		retries, err := tx.DoTx(t.Context(), w.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.WorkItem, error) {
			return w.store.WorkItems().ListWorkItems(ctx, 10)
		})
		if err != nil || len(retries) != 1 {
			t.Fatalf("retries scheduled = %d, %v", len(retries), err)
		}
		time.Sleep(time.Until(retries[0].NotBefore) + time.Millisecond)
		if !w.runOne() {
			t.Fatal("the retry did not run once it was due")
		}
		if w.model.callCount() != 2 {
			t.Fatalf("the model was called %d times, want 2", w.model.callCount())
		}
		if n := w.items(); n != 1 {
			t.Fatalf("%d items are scheduled, want the next retry only", n)
		}
	})
}

// Work for a request that was cancelled is not due. The item is deleted and
// the model is not called.
func TestWorkerDropsTheWorkOfACancelledRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorkerTest(t)
		_, err := tx.DoTx(t.Context(), w.db, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, w.provider.convo.CancelRequest(ctx, w.request)
		})
		if err != nil {
			t.Fatalf("cancel: %v", err)
		}

		if !w.runOne() {
			t.Fatal("no work was scheduled")
		}
		if w.model.callCount() != 0 {
			t.Errorf("the model was called %d times, want 0", w.model.callCount())
		}
		if n := w.items(); n != 0 {
			t.Errorf("%d items are left", n)
		}
	})
}

// An item that fails to prepare is tried again after a backoff.
func TestWorkerRetriesAFailedItemAfterABackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorkerTest(t)
		w.provider.setFailing(true)
		if !w.runOne() {
			t.Fatal("no work was scheduled")
		}
		if w.runOne() {
			t.Fatal("the item was taken again before its backoff")
		}

		time.Sleep(failedWorkItemBackoff)
		w.provider.setFailing(false)
		if !w.runOne() {
			t.Fatal("the item was not taken again after its backoff")
		}
		if w.model.callCount() != 1 {
			t.Errorf("the model was called %d times, want 1", w.model.callCount())
		}
	})
}

// An item that fails on every attempt ends its request with an error, and is
// deleted, even when what fails is loading its mesh.
func TestWorkerGivesUpOnAnItemThatKeepsFailing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorkerTest(t)
		w.provider.setFailing(true)
		for range maxWorkItemAttempts {
			if !w.runOne() {
				t.Fatal("the item was not taken again")
			}
			time.Sleep(failedWorkItemBackoffCap)
		}

		if !w.runOne() {
			t.Fatal("the item was not taken a last time")
		}
		if w.model.callCount() != 0 {
			t.Errorf("the model was called %d times, want 0", w.model.callCount())
		}
		if n := w.items(); n != 0 {
			t.Errorf("%d items are left", n)
		}
		types := w.outputs()
		if len(types) == 0 || types[len(types)-1] != conversation.RequestOutputTypeError {
			t.Errorf("outputs = %v, want the request to end with an error", types)
		}
	})
}

// fullTools serves one tool, full, whose result finds no room to be stored. It
// counts the times it runs.
type fullTools struct {
	mu   sync.Mutex
	runs int
}

func (f *fullTools) PrepareToolRequest(context.Context, *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	return f, nil
}

func (f *fullTools) ResumeToolRequest(context.Context, *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return nil, externaltool.ErrNeverSuspends
}

func (f *fullTools) Perform(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs++
	return nil
}

func (f *fullTools) Commit(context.Context, conversation.Request, externaltool.Suspend) (externaltool.ToolCallResult, error) {
	return nil, perrors.WithMessage(perrors.ErrStorageFull, "This organization has used its storage.")
}

func (f *fullTools) PrepareAgentContext(context.Context, conversation.Conversation, conversation.RequestID) (agentcontext.Context, error) {
	full, _ := url.Parse("test://tools/full")
	return agentcontext.Static{Tools: []*externaltool.Definition{{
		URL:         full,
		Name:        "full",
		MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{AdditionalProperties: optional.Of(true)}),
	}}}, nil
}

// A result that finds no room to be stored would find none the next time, so
// the request ends with the reason at once, and the tool is not run again.
func TestWorkerEndsTheRequestOfAResultWithNoRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tools := &fullTools{}
		w := newWorkerTestWith(t, modeltest.NewScript(modeltest.Respond(modeltest.Call("c1", "full"))),
			tools, externaltool.NewSchemeToolExecutor(map[string]externaltool.ToolExecutor{"test": tools}))
		for w.runOne() {
		}

		if n := w.items(); n != 0 {
			t.Errorf("%d items are left", n)
		}
		if tools.runs != 1 {
			t.Errorf("the tool ran %d times, want once", tools.runs)
		}
		types := w.outputs()
		if len(types) == 0 || types[len(types)-1] != conversation.RequestOutputTypeError {
			t.Fatalf("outputs = %v, want the request to end with an error", types)
		}
		if got := w.lastOutput(); !strings.Contains(got, "has used its storage") {
			t.Errorf("the request ended with %s, want the reason", got)
		}
	})
}

// Items are taken once they are due, the earliest first, and an item in
// flight is not taken again.
func TestWorkItemsAreTakenWhenDueInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorkerTest(t)
		ctx := t.Context()
		requestID := mustRequestID(t, w.request)
		insert := func(name string, notBefore time.Time) {
			_, err := tx.DoTx(ctx, w.db, nil, func(ctx context.Context) (struct{}, error) {
				return struct{}{}, w.store.WorkItems().InsertWorkItem(ctx, w.provider.convo.InternalID, requestID, serializable.VString(name), notBefore)
			})
			if err != nil {
				t.Fatalf("insert %s: %v", name, err)
			}
		}
		insert("later", time.Now().UTC().Add(time.Minute))
		insert("now", time.Now().UTC())

		inFlight := make(map[convdb.WorkItemID]bool)
		var taken []string
		takeDue := func() {
			for {
				item, _, err := w.worker.take(ctx, inFlight)
				if err != nil {
					t.Fatalf("take: %v", err)
				}
				if item == nil {
					return
				}
				inFlight[item.ID] = true
				name, _ := item.Token.(serializable.VString)
				taken = append(taken, string(name))
			}
		}
		takeDue()
		time.Sleep(time.Minute)
		takeDue()

		// The first item is the request's first step, which has no name here.
		want := []string{"", "now", "later"}
		if len(taken) != len(want) {
			t.Fatalf("took %q, want %q", taken, want)
		}
		for i := range want {
			if taken[i] != want[i] {
				t.Fatalf("took %q, want %q", taken, want)
			}
		}
	})
}

// A worker that starts runs the items a stopped process left, and runs each
// one once even with several workers.
func TestAWorkerRunsItemsLeftByAStoppedProcess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorkerTest(t)
		w.worker.workers = 4

		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			w.worker.Run(ctx)
		}()

		synctest.Wait()
		if w.model.callCount() != 1 {
			t.Errorf("the model was called %d times, want once", w.model.callCount())
		}
		cancel()
		<-done
	})
}

func mustRequestID(t *testing.T, id conversation.RequestID) convdb.ConversationRequestID {
	t.Helper()
	parsed, err := common.ParseID[convdb.ConversationRequest](string(id))
	if err != nil {
		t.Fatalf("request id: %v", err)
	}
	return parsed
}
