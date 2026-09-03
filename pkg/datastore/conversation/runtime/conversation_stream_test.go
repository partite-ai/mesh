package runtime_test

import (
	"bytes"
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	conversation "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

func setupStore(t *testing.T) (*runtime.ConversationStore, *tx.DB) {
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
	txDB := tx.NewDB(txp)
	return runtime.NewConversationStore(txDB, txp.ChangeNotifier()), txDB
}

func jsonValue(t *testing.T, s string) serializable.Value {
	t.Helper()
	v, err := serializable.ReadJSON(bytes.NewReader([]byte(s)))
	if err != nil {
		t.Fatalf("read json: %v", err)
	}
	return v
}

// TestGetRequestOutputsSeesWritesUnderPinnedAmbientReadTx verifies that a
// stream still observes new outputs when the caller holds one read-only
// ambient transaction open for the stream's whole duration. SQLite pins a
// read transaction's snapshot at its first read, so a fetch that ran on the
// ambient transaction could never observe writes committed afterward by
// other connections, and the stream would hang until the caller's context
// times out. Every fetch must run in its own fresh transaction.
func TestGetRequestOutputsSeesWritesUnderPinnedAmbientReadTx(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)

	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "mesh-1", "v1")
	})
	if err != nil {
		t.Fatalf("new conversation: %v", err)
	}
	req, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequest, error) {
		return cs.AddRequest(ctx, conv.InternalID, jsonValue(t, `{"q":"hi"}`), nil)
	})
	if err != nil {
		t.Fatalf("add request: %v", err)
	}

	// One output exists before the stream starts. Receiving it below proves
	// the stream is past its initial fetch and has registered its watcher,
	// so the later write cannot race the watch registration.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, cs.AddRequestOutput(ctx, conv.InternalID, req.ID,
			conversation.RequestOutputTypeMessage, jsonValue(t, `"first"`), nil,
			optional.Optional[convdb.ConversationRequestOutputID]{})
	}); err != nil {
		t.Fatalf("add output: %v", err)
	}

	// One long-lived ambient read transaction for the whole stream,
	// never refreshed until the stream ends — simulates a caller that
	// wraps the entire request in a transaction.
	ambientCtx, _, done, err := txDB.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		t.Fatalf("open ambient read tx: %v", err)
	}
	defer done()

	type got struct {
		output conversation.RequestOutput
		err    error
	}
	results := make(chan got, 8)
	go func() {
		defer close(results)
		for output, err := range cs.GetRequestOutputs(ambientCtx, conv.InternalID, req.ID) {
			results <- got{output, err}
			if err != nil {
				return
			}
		}
	}()

	first := <-results
	if first.err != nil || first.output.OutputType != conversation.RequestOutputTypeMessage {
		t.Fatalf("first output: %+v", first)
	}

	// Committed from a separate connection while the stream waits: this
	// write is visible to the stream only if the post-wake fetch runs in a
	// fresh transaction, not on the pinned ambient one.
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, cs.AddRequestOutput(ctx, conv.InternalID, req.ID,
			conversation.RequestOutputTypeResponse, jsonValue(t, `"done"`), nil,
			optional.Optional[convdb.ConversationRequestOutputID]{})
	}); err != nil {
		t.Fatalf("add terminal output: %v", err)
	}

	second := <-results
	if second.err != nil || second.output.OutputType != conversation.RequestOutputTypeResponse {
		t.Fatalf("second output: %+v", second)
	}
	if second.output.ID <= first.output.ID {
		t.Fatalf("outputs out of order: %d then %d", first.output.ID, second.output.ID)
	}

	if _, more := <-results; more {
		t.Fatal("stream did not end after terminal output")
	}
}

// TestGetRequestOutputsWithNoAmbientTransaction streams a request's outputs
// to completion using a plain context with no ambient transaction at all.
// GetRequestOutputs must work standalone; callers are not required to
// supply a transaction.
func TestGetRequestOutputsWithNoAmbientTransaction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)

	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "mesh-1", "v1")
	})
	if err != nil {
		t.Fatalf("new conversation: %v", err)
	}
	req, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequest, error) {
		return cs.AddRequest(ctx, conv.InternalID, jsonValue(t, `{"q":"hi"}`), nil)
	})
	if err != nil {
		t.Fatalf("add request: %v", err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, cs.AddRequestOutput(ctx, conv.InternalID, req.ID,
			conversation.RequestOutputTypeMessage, jsonValue(t, `"first"`), nil,
			optional.Optional[convdb.ConversationRequestOutputID]{})
	}); err != nil {
		t.Fatalf("add output: %v", err)
	}

	type got struct {
		output conversation.RequestOutput
		err    error
	}
	results := make(chan got, 8)
	go func() {
		defer close(results)
		// context.Background() carries no ambient transaction: the request
		// lookup and every fetch inside GetRequestOutputs must open its own.
		for output, err := range cs.GetRequestOutputs(context.Background(), conv.InternalID, req.ID) {
			results <- got{output, err}
			if err != nil {
				return
			}
		}
	}()

	first := <-results
	if first.err != nil || first.output.OutputType != conversation.RequestOutputTypeMessage {
		t.Fatalf("first output: %+v", first)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, cs.AddRequestOutput(ctx, conv.InternalID, req.ID,
			conversation.RequestOutputTypeResponse, jsonValue(t, `"done"`), nil,
			optional.Optional[convdb.ConversationRequestOutputID]{})
	}); err != nil {
		t.Fatalf("add terminal output: %v", err)
	}

	second := <-results
	if second.err != nil || second.output.OutputType != conversation.RequestOutputTypeResponse {
		t.Fatalf("second output: %+v", second)
	}
	if second.output.ID <= first.output.ID {
		t.Fatalf("outputs out of order: %d then %d", first.output.ID, second.output.ID)
	}

	if _, more := <-results; more {
		t.Fatal("stream did not end after terminal output")
	}
}

// TestGetRequestOutputsNonBlockingWithNoAmbientTransaction covers the
// nonblocking path with a plain context that carries no ambient
// transaction. The nonblocking fetch must open its own read transaction
// (like the blocking path) rather than requiring the caller's transaction,
// and must still return the already-committed outputs.
func TestGetRequestOutputsNonBlockingWithNoAmbientTransaction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)

	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "mesh-1", "v1")
	})
	if err != nil {
		t.Fatalf("new conversation: %v", err)
	}
	req, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequest, error) {
		return cs.AddRequest(ctx, conv.InternalID, jsonValue(t, `{"q":"hi"}`), nil)
	})
	if err != nil {
		t.Fatalf("add request: %v", err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, cs.AddRequestOutput(ctx, conv.InternalID, req.ID,
			conversation.RequestOutputTypeMessage, jsonValue(t, `"first"`), nil,
			optional.Optional[convdb.ConversationRequestOutputID]{})
	}); err != nil {
		t.Fatalf("add output: %v", err)
	}

	var outputs []conversation.RequestOutput
	// context.Background() carries no ambient transaction: the nonblocking
	// fetch must open its own, the same as the blocking path.
	for output, err := range cs.GetRequestOutputs(context.Background(), conv.InternalID, req.ID, conversation.GetRequestOutputsOptionNonBlocking{}) {
		if err != nil {
			t.Fatalf("nonblocking fetch: %v", err)
		}
		outputs = append(outputs, output)
	}

	if len(outputs) != 1 || outputs[0].OutputType != conversation.RequestOutputTypeMessage {
		t.Fatalf("outputs: %+v", outputs)
	}
}
