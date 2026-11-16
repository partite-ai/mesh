package mcp_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	mcpqdb "github.com/partite-ai/mesh/pkg/datastore/mcpqueue"
	mcpqmigrations "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/migrations"
	mcpqruntime "github.com/partite-ai/mesh/pkg/datastore/mcpqueue/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

var registerStdlibOnce sync.Once

type unusedModel struct{}

func (unusedModel) ModelFor(context.Context, model.Complexity, map[string]string) model.Model {
	panic("no model is called by these tests")
}

type noTools struct{}

func (noTools) PrepareAgentContext(context.Context, conversation.Conversation, conversation.RequestID) (agentcontext.Context, error) {
	return agentcontext.Static{}, nil
}

// meshProvider finds the one conversation of a test. It fails while failing
// is set. Loading another conversation reports its error in others.
type meshProvider struct {
	mu      sync.Mutex
	convo   *convruntime.Conversation
	mesh    *mesh.Mesh
	failing bool
	others  map[string]error
}

func (p *meshProvider) GetConversationMesh(_ context.Context, conversationID string) (conversation.Conversation, *mesh.Mesh, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err, ok := p.others[conversationID]; ok {
		return nil, nil, err
	}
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

type deliveryTest struct {
	t        *testing.T
	db       *tx.DB
	queueDB  *tx.DB
	store    *convruntime.ConversationStore
	queue    *mcpqruntime.McpRequestStore
	provider *meshProvider
	cp       checkpoint.ID
}

// openDB opens a database of its own, as the local server does for the runs
// and for the MCP queue.
func openDB(t *testing.T, name string, migrate func(*sql.DB, string) error) (*tx.DB, changenotifier.ChangeNotifier) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/" + name + "?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("migrate %s: %v", name, err)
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
	return tx.NewDB(txp), txp.ChangeNotifier()
}

// newDeliveryTest makes a conversation whose agent waits on one tool call,
// queued to a relay, as a call through a tunnel does. queueFirst queues other
// calls ahead of it.
func newDeliveryTest(t *testing.T, queueFirst ...func(ctx context.Context, d *deliveryTest) error) *deliveryTest {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	db, notifier := openDB(t, "mesh.db", convmigrations.Migrate)
	queueDB, queueNotifier := openDB(t, "mcpqueue.db", mcpqmigrations.Migrate)
	d := &deliveryTest{
		t:       t,
		db:      db,
		queueDB: queueDB,
		store:   convruntime.NewConversationStore(db, notifier, nil),
		queue:   mcpqruntime.NewMcpRequestStore(queueDB, queueNotifier, mcpqdb.NewMcpQueueRequestQueries(queueDB)),
	}

	var b mesh.Builder
	an := b.AddAgentNode("agent", &serializable.TMap{AdditionalProperties: optional.Of(true)},
		"test agent", "", nil, 0, noTools{})
	b.AddInput("ask", "ask", an, &mesh.ResponseDescription{
		Name:        "answer",
		Description: "Answer the question",
		MessageType: &serializable.TMap{AdditionalProperties: optional.Of(true)},
	})
	built, err := b.Build(unusedModel{}, externaltool.NewSchemeToolExecutor(nil), d.store.Checkpointer(), d.store.WorkItemDispatcher(), nil, 0, 0, 0)
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	ctx := t.Context()
	_, err = tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		convo, err := d.store.NewConversation(ctx, "mesh-1", "v1")
		if err != nil {
			return struct{}{}, err
		}
		req, err := d.store.AddRequest(ctx, convo.InternalID, serializable.NewMap(), nil)
		if err != nil {
			return struct{}{}, err
		}
		d.provider = &meshProvider{convo: convo, mesh: built}

		checkpointer := d.store.Checkpointer()
		d.cp, err = checkpointer.AddCheckpoint(ctx, convo, &checkpoint.New{
			RequestID: conversation.RequestID(req.ID.ExternalRepresentation()),
			NodeID:    "agent",
			Parts:     []serializable.Value{serializable.VString("input")},
			Actions: []*checkpoint.Action{{
				ActionID:   "call-1",
				ActionType: checkpoint.ActionTypeCallTool,
				Target:     serializable.VString("mcp://conn-1/tools/slow"),
				Input:      serializable.NewMap(),
			}},
		})
		if err != nil {
			return struct{}{}, err
		}
		if err := checkpointer.AddSuspension(ctx, convo, d.cp, "call-1", "mcp.reply", nil); err != nil {
			return struct{}{}, err
		}
		for _, queue := range queueFirst {
			if err := queue(ctx, d); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, d.queue.CreateRequest(ctx, "conn-1", "rpc-1", serializable.NewMap(
			serializable.ObjectProperty{Key: "conversation_id", Value: serializable.VString(convo.ID())},
			serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString("conn-1")},
			serializable.ObjectProperty{Key: "token", Value: checkpoint.ToolCallToken(d.cp, "call-1").Value()},
		), &mcp.QueueRequest{
			ConversationID: convo.ID(),
			Message:        json.RawMessage(`{"jsonrpc":"2.0","id":"rpc-1","method":"tools/call","params":{"name":"slow"}}`),
		})
	})
	if err != nil {
		t.Fatalf("set up the waiting call: %v", err)
	}
	return d
}

// queueCallFor queues a call ahead of the test's own, for a conversation that
// loading reports err for.
func queueCallFor(conversationID string, err error) func(ctx context.Context, d *deliveryTest) error {
	return func(ctx context.Context, d *deliveryTest) error {
		d.provider.others = map[string]error{conversationID: err}
		return d.queue.CreateRequest(ctx, "conn-1", "rpc-0", serializable.NewMap(
			serializable.ObjectProperty{Key: "conversation_id", Value: serializable.VString(conversationID)},
			serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString("conn-1")},
			serializable.ObjectProperty{Key: "token", Value: checkpoint.ToolCallToken(d.cp, "call-0").Value()},
		), &mcp.QueueRequest{
			ConversationID: conversationID,
			Message:        json.RawMessage(`{"jsonrpc":"2.0","id":"rpc-0","method":"tools/call","params":{"name":"slow"}}`),
		})
	}
}

// reply answers the oldest queued call as a relay does. The answer is an error
// the server returned, which the agent sees as a failed call.
func (d *deliveryTest) reply() {
	d.t.Helper()
	d.replyWith(`{"jsonrpc":"2.0","id":"rpc-1","error":{"code":-32000,"message":"the tool broke"}}`)
}

// replyWith answers the oldest queued call with message.
func (d *deliveryTest) replyWith(message string) {
	d.t.Helper()
	ctx := d.t.Context()
	delivered, err := d.queue.TakeOutboundRequest(ctx, "conn-1", nil, nil, nil, optional.Of(time.Minute))
	if err != nil || delivered == nil {
		d.t.Fatalf("take the queued call: %v, %v", delivered, err)
	}
	err = d.queue.CompleteRequest(ctx, delivered.Receipt, &mcp.QueueRequest{Message: json.RawMessage(message)})
	if err != nil {
		d.t.Fatalf("complete the queued call: %v", err)
	}
}

func (d *deliveryTest) state() *checkpoint.State {
	d.t.Helper()
	st, err := tx.DoTx(d.t.Context(), d.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*checkpoint.State, error) {
		return d.store.Checkpointer().Load(ctx, d.provider.convo, d.cp)
	})
	if err != nil {
		d.t.Fatalf("load the checkpoint: %v", err)
	}
	return st
}

// replyWaiting reports whether a reply is waiting to be delivered, now or
// later. It claims nothing.
func (d *deliveryTest) replyWaiting() bool {
	d.t.Helper()
	ctx, _, done, err := d.queueDB.TransactionCtx(d.t.Context(), nil)
	if err != nil {
		d.t.Fatalf("transaction: %v", err)
	}
	defer done()
	_, ok, err := d.queue.ClaimAsyncResponse(ctx, time.Now().Add(24*time.Hour))
	if err != nil {
		d.t.Fatalf("claim: %v", err)
	}
	return ok
}

func (d *deliveryTest) startDelivery() {
	h := mcp.NewAsyncDeliveryHandler(d.db, d.queueDB, d.queue, d.provider)
	d.t.Cleanup(func() {
		h.Close()
		synctest.Wait()
	})
}

// A reply resumes the call it is for: the call is scheduled to resume with
// the reply, and the reply is consumed, all in one commit.
func TestAsyncReplyResumesTheWaitingCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDeliveryTest(t)
		d.startDelivery()
		d.reply()
		time.Sleep(time.Millisecond)
		synctest.Wait()

		r := d.state().Resumptions["call-1"]
		if text, _ := r.Response.Value.(serializable.VString); r == nil || !strings.Contains(string(text), "the tool broke") {
			t.Fatalf("the call resumes with %+v, want the reply", r)
		}
		items, err := tx.DoTx(t.Context(), d.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.WorkItem, error) {
			return d.store.WorkItems().ListWorkItems(ctx, 10)
		})
		if err != nil || len(items) != 1 {
			t.Errorf("the call was not scheduled to resume: %d items, %v", len(items), err)
		}
		if d.replyWaiting() {
			t.Error("the reply is still waiting after it was delivered")
		}
	})
}

// A reply that fails to resume its call is not consumed. It is delivered once
// resuming works again.
func TestAsyncReplyThatFailsToResumeIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDeliveryTest(t)
		d.provider.setFailing(true)
		d.startDelivery()
		d.reply()
		time.Sleep(time.Millisecond)
		synctest.Wait()

		if _, ok := d.state().Resumptions["call-1"]; ok {
			t.Fatal("the reply was recorded although resuming failed")
		}

		d.provider.setFailing(false)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if _, ok := d.state().Resumptions["call-1"]; !ok {
			t.Fatal("the reply was not delivered once resuming worked")
		}
		if d.replyWaiting() {
			t.Error("the reply is still waiting after it was delivered")
		}
	})
}

// A reply for a call that already has a result resumes nothing, and is
// consumed.
func TestAsyncReplyForAFinishedCallIsConsumed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDeliveryTest(t)
		_, err := tx.DoTx(t.Context(), d.db, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, d.store.Checkpointer().AddResult(ctx, d.provider.convo, d.cp, &checkpoint.Result{
				ActionID: "call-1",
				Results:  []serializable.Value{serializable.VString("first")},
			})
		})
		if err != nil {
			t.Fatalf("add result: %v", err)
		}

		d.startDelivery()
		d.reply()
		time.Sleep(time.Millisecond)
		synctest.Wait()

		if st := d.state(); st.Results["call-1"].IsError || st.Resumptions["call-1"] != nil {
			t.Errorf("the late reply changed the call: result %+v, resumption %+v", st.Results["call-1"], st.Resumptions["call-1"])
		}
		if d.replyWaiting() {
			t.Error("the late reply was not consumed")
		}
	})
}

// A reply that names no run it could resume is dropped, and the replies behind
// it are still delivered.
func TestAnUndeliverableReplyDoesNotHoldUpTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDeliveryTest(t, func(ctx context.Context, d *deliveryTest) error {
			return d.queue.CreateRequest(ctx, "conn-1", "rpc-0", serializable.NewMap(
				serializable.ObjectProperty{Key: "conversation_id", Value: serializable.VString(d.provider.convo.ID())},
				serializable.ObjectProperty{Key: "connection_id", Value: serializable.VString("conn-1")},
				serializable.ObjectProperty{Key: "token", Value: serializable.VString("not a token")},
			), &mcp.QueueRequest{
				ConversationID: d.provider.convo.ID(),
				Message:        json.RawMessage(`{"jsonrpc":"2.0","id":"rpc-0","method":"tools/call","params":{"name":"slow"}}`),
			})
		})
		d.reply()
		d.reply()

		d.startDelivery()
		time.Sleep(time.Millisecond)
		synctest.Wait()

		if _, ok := d.state().Resumptions["call-1"]; !ok {
			t.Fatal("the deliverable reply was held up")
		}
		if d.replyWaiting() {
			t.Error("a reply is still waiting")
		}
	})
}

// A reply that keeps failing to resume is put off with growing delays, and the
// replies behind it are delivered meanwhile.
func TestAReplyThatKeepsFailingDoesNotHoldUpTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDeliveryTest(t, queueCallFor("conv-broken", errors.New("the mesh could not be loaded")))
		d.reply()
		d.reply()

		d.startDelivery()
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if _, ok := d.state().Resumptions["call-1"]; !ok {
			t.Fatal("the reply behind the failing one was held up")
		}

		time.Sleep(10 * time.Second)
		synctest.Wait()
		if !d.replyWaiting() {
			t.Fatal("the failing reply was dropped")
		}
		// Tried at 0s, 1s, 3s and 7s.
		if attempts := d.replyAttempts(); attempts != 4 {
			t.Errorf("the failing reply was tried %d times in 10s, want 4", attempts)
		}
	})
}

// replyAttempts is how many times the waiting reply failed to resume.
func (d *deliveryTest) replyAttempts() int {
	d.t.Helper()
	attempts, err := tx.DoTx(d.t.Context(), d.queueDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (int, error) {
		for row, err := range d.queueDB.Query(ctx, "SELECT reply_attempts FROM mcp_queue_request WHERE status = 3") {
			if err != nil {
				return 0, err
			}
			var attempts int
			return attempts, row.Scan(&attempts)
		}
		return 0, errors.New("no reply is waiting")
	})
	if err != nil {
		d.t.Fatalf("read the attempts: %v", err)
	}
	return attempts
}

// A reply for a conversation that no longer exists is dropped.
func TestAReplyForAConversationThatIsGoneIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDeliveryTest(t, queueCallFor("conv-gone", fmt.Errorf("failed to get conversation: %w", mcp.ErrConversationGone)))
		d.reply()
		d.reply()

		d.startDelivery()
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if _, ok := d.state().Resumptions["call-1"]; !ok {
			t.Fatal("the deliverable reply was held up")
		}
		if d.replyWaiting() {
			t.Error("the reply for the conversation that is gone was kept")
		}
	})
}

// A reply that cannot be read still resumes the call it is for, which then
// fails, so the run continues.
func TestAnUnreadableReplyStillResumesTheCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDeliveryTest(t)
		d.startDelivery()
		d.replyWith(`{"jsonrpc":"2.0","id":"rpc-1","result":{"content":"not a list"}}`)
		time.Sleep(time.Millisecond)
		synctest.Wait()

		if _, ok := d.state().Resumptions["call-1"]; !ok {
			t.Fatal("the call wasn't resumed with the reply")
		}
		if d.replyWaiting() {
			t.Error("the unreadable reply is still waiting")
		}
	})
}

// A call to a tunnel that waits for its reply can be made while the main
// write lock is held, as a GraphQL mutation holds it: the queue has a lock of
// its own.
func TestASynchronousTunnelCallInsideAWriteTransaction(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	db, _ := openDB(t, "mesh.db", convmigrations.Migrate)
	queueDB, queueNotifier := openDB(t, "mcpqueue.db", mcpqmigrations.Migrate)
	queue := mcpqruntime.NewMcpRequestStore(queueDB, queueNotifier, mcpqdb.NewMcpQueueRequestQueries(queueDB))

	go func() {
		delivered, err := queue.TakeOutboundRequest(ctx, "conn-1", nil, nil, nil, optional.Of(time.Minute))
		if err != nil || delivered == nil {
			return
		}
		_ = queue.CompleteRequest(ctx, delivered.Receipt, &mcp.QueueRequest{
			Message: json.RawMessage(`{"jsonrpc":"2.0","id":"rpc-1","result":{}}`),
		})
	}()

	_, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		_, err := queue.SendSynchronousRequest(ctx, "conn-1", "rpc-1", &mcp.QueueRequest{
			Message: json.RawMessage(`{"jsonrpc":"2.0","id":"rpc-1","method":"tools/call","params":{"name":"slow"}}`),
		})
		return struct{}{}, err
	})
	if err != nil {
		t.Fatalf("the call made in a write transaction: %v", err)
	}
}
