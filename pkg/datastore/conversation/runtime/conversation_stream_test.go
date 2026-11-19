package runtime_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	conversation "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/transfer"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

func setupStore(t *testing.T, opts ...runtime.ConversationStoreOption) (*runtime.ConversationStore, *tx.DB) {
	t.Helper()
	cs, txDB, _ := setupStoreWithAssets(t, opts...)
	return cs, txDB
}

// setupStoreWithAssets returns a conversation store and the asset store it
// opens assets with, which keeps their bytes in a temporary folder.
func setupStoreWithAssets(t *testing.T, opts ...runtime.ConversationStoreOption) (*runtime.ConversationStore, *tx.DB, *runtime.AssetStore) {
	t.Helper()
	return setupStoreWithNotifier(t, nil, opts...)
}

// setupStoreWithNotifier is setupStoreWithAssets with the store's change
// notifier wrapped by wrapNotifier, when it is set.
func setupStoreWithNotifier(t *testing.T, wrapNotifier func(changenotifier.ChangeNotifier) changenotifier.ChangeNotifier, opts ...runtime.ConversationStoreOption) (*runtime.ConversationStore, *tx.DB, *runtime.AssetStore) {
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
	blobs, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	assets := runtime.NewAssetStore(txDB, blob.NewStore(txDB, convdb.NewBlobQueries(txDB), blobs, 0, transfer.NewService(transfer.NewMemGrantStore()), convdb.BlobContentStoreName))
	var notifier changenotifier.ChangeNotifier = txp.ChangeNotifier()
	if wrapNotifier != nil {
		notifier = wrapNotifier(notifier)
	}
	return runtime.NewConversationStore(txDB, notifier, assets, opts...), txDB, assets
}

func jsonValue(t *testing.T, s string) serializable.Value {
	t.Helper()
	v, err := serializable.ReadRawJSON(bytes.NewReader([]byte(s)))
	if err != nil {
		t.Fatalf("read json: %v", err)
	}
	return v
}

// setupRequest creates a conversation and one request, and commits the given
// outputs to it.
func setupRequest(t *testing.T, ctx context.Context, cs *runtime.ConversationStore, txDB *tx.DB) (*runtime.Conversation, *convdb.ConversationRequest) {
	t.Helper()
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
	return conv, req
}

func addOutput(t *testing.T, ctx context.Context, cs *runtime.ConversationStore, txDB *tx.DB, conv *runtime.Conversation, req *convdb.ConversationRequest, typ conversation.RequestOutputType, data string) {
	t.Helper()
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := cs.AddRequestOutput(ctx, conv.InternalID, req.ID, optional.Optional[convdb.NotificationChannelID]{}, typ, jsonValue(t, data), nil,
			optional.Optional[convdb.ConversationRequestOutputID]{})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("add %s output: %v", typ, err)
	}
}

// streamOutputs runs a blocking stream in the background and returns its
// results in order.
func streamOutputs(ctx context.Context, cs *runtime.ConversationStore, conv *runtime.Conversation, req *convdb.ConversationRequest, opts ...conversation.GetRequestOutputsOption) <-chan got {
	results := make(chan got, 8)
	go func() {
		defer close(results)
		for output, err := range cs.GetRequestOutputs(ctx, conv.InternalID, req.ID, opts...) {
			results <- got{output, err}
			if err != nil {
				return
			}
		}
	}()
	return results
}

type got struct {
	output conversation.RequestOutput
	err    error
}

func assertStreamsToCompletion(t *testing.T, ctx context.Context, cs *runtime.ConversationStore, txDB *tx.DB, conv *runtime.Conversation, req *convdb.ConversationRequest, results <-chan got) {
	t.Helper()
	first := <-results
	if first.err != nil || first.output.OutputType != conversation.RequestOutputTypeMessage {
		t.Fatalf("first output: %+v", first)
	}

	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeResponse, `"done"`)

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

// TestGetRequestOutputsLoadInNewTxWithNoAmbientTransaction streams a request's
// outputs to completion from a plain context. LoadInNewTx opens a read
// transaction for every load, so the stream needs none from the caller.
func TestGetRequestOutputsLoadInNewTxWithNoAmbientTransaction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeMessage, `"first"`)

	results := streamOutputs(context.Background(), cs, conv, req, runtime.LoadInNewTx(txDB))
	assertStreamsToCompletion(t, ctx, cs, txDB, conv, req, results)
}

// TestGetRequestOutputsLoadInNewTxSeesCommitsAfterPinnedAmbientTransaction
// streams under an ambient read transaction whose snapshot predates the
// terminal output. LoadInNewTx must open its own transactions, not reuse the
// ambient one, or the stream never sees the later commit.
func TestGetRequestOutputsLoadInNewTxSeesCommitsAfterPinnedAmbientTransaction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeMessage, `"first"`)

	ambientCtx, _, done, err := txDB.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		t.Fatalf("open ambient read tx: %v", err)
	}
	defer done()
	// Pin the ambient snapshot before any later commit.
	if _, err := cs.GetConversationRequests(ambientCtx, conv.InternalID); err != nil {
		t.Fatalf("pin snapshot: %v", err)
	}

	results := streamOutputs(ambientCtx, cs, conv, req, runtime.LoadInNewTx(txDB))
	assertStreamsToCompletion(t, ctx, cs, txDB, conv, req, results)
}

// TestGetRequestOutputsNonBlockingInAmbientTransaction covers the nonblocking
// path inside a caller's read transaction: it reads in that transaction and
// returns the committed outputs.
func TestGetRequestOutputsNonBlockingInAmbientTransaction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeMessage, `"first"`)

	outputs, err := tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]conversation.RequestOutput, error) {
		var outputs []conversation.RequestOutput
		for output, err := range cs.GetRequestOutputs(ctx, conv.InternalID, req.ID, conversation.GetRequestOutputsOptionNonBlocking{}) {
			if err != nil {
				return nil, err
			}
			outputs = append(outputs, output)
		}
		return outputs, nil
	})
	if err != nil {
		t.Fatalf("nonblocking fetch: %v", err)
	}
	if len(outputs) != 1 || outputs[0].OutputType != conversation.RequestOutputTypeMessage {
		t.Fatalf("outputs: %+v", outputs)
	}
}

// A stream waiting for a request's next output ends when the conversation is
// deleted, with an error that reads as a request that was not found. The
// request is cancelled in the same transaction that deletes it, so the stream
// never reads the cancelled output.
func TestAStreamEndsWhenItsConversationIsDeleted(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeMessage, `"first"`)

	results := streamOutputs(ctx, cs, conv, req, runtime.LoadInNewTx(txDB))
	if first := <-results; first.err != nil {
		t.Fatalf("first output: %v", first.err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := cs.Delete(ctx, []convdb.ConversationID{conv.InternalID})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("delete conversation: %v", err)
	}

	end := <-results
	if !errors.Is(end.err, sql.ErrNoRows) {
		t.Fatalf("the stream ended with %v, want a request that was not found", end.err)
	}
	if _, more := <-results; more {
		t.Fatal("the stream continued after its conversation was deleted")
	}
}

// wakeAllNotifier is a change notifier whose watchers can all be woken at
// once, as the Postgres notifier wakes them when it reconnects.
type wakeAllNotifier struct {
	changenotifier.ChangeNotifier
	mu       sync.Mutex
	watchers []*wakeableWatcher
}

func (n *wakeAllNotifier) Watch(eventType changenotifier.EventType, table string, filters ...changenotifier.Filter) changenotifier.Watcher {
	w := &wakeableWatcher{Watcher: n.ChangeNotifier.Watch(eventType, table, filters...), woken: make(chan struct{}, 1)}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.watchers = append(n.watchers, w)
	return w
}

func (n *wakeAllNotifier) wakeAll() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, w := range n.watchers {
		select {
		case w.woken <- struct{}{}:
		default:
		}
	}
}

type wakeableWatcher struct {
	changenotifier.Watcher
	woken chan struct{}
}

func (w *wakeableWatcher) Wait(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	waited := make(chan error, 1)
	go func() { waited <- w.Watcher.Wait(ctx) }()
	select {
	case <-w.woken:
		return nil
	case err := <-waited:
		return err
	}
}

// A change notifier wakes every watcher when it reconnects. A stream woken
// that way keeps waiting for its request's outputs, and still ends when the
// conversation is deleted.
func TestAStreamOutlivesAWakeOfEveryWatcher(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	notifier := &wakeAllNotifier{}
	cs, txDB, _ := setupStoreWithNotifier(t, func(n changenotifier.ChangeNotifier) changenotifier.ChangeNotifier {
		notifier.ChangeNotifier = n
		return notifier
	})
	conv, req := setupRequest(t, ctx, cs, txDB)
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeMessage, `"first"`)

	results := streamOutputs(ctx, cs, conv, req, runtime.LoadInNewTx(txDB))
	if first := <-results; first.err != nil {
		t.Fatalf("first output: %v", first.err)
	}

	notifier.wakeAll()
	addOutput(t, ctx, cs, txDB, conv, req, conversation.RequestOutputTypeMessage, `"second"`)
	if second := <-results; second.err != nil {
		t.Fatalf("after every watcher woke, the stream ended with %v, want the second output", second.err)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := cs.Delete(ctx, []convdb.ConversationID{conv.InternalID})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("delete conversation: %v", err)
	}
	if end := <-results; !errors.Is(end.err, sql.ErrNoRows) {
		t.Fatalf("the stream ended with %v, want a request that was not found", end.err)
	}
}

// A conversation's active requests are found by their IDs alone, in the order
// they were made, and a request that ended is left out.
func TestActiveRequestIDsAreTheRequestsStillActive(t *testing.T) {
	ctx := context.Background()
	cs, txDB := setupStore(t)
	conv, first := setupRequest(t, ctx, cs, txDB)
	ids, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) ([]conversation.RequestID, error) {
		second, err := cs.AddRequest(ctx, conv.InternalID, jsonValue(t, `{"q":"again"}`), nil)
		if err != nil {
			return nil, err
		}
		third, err := cs.AddRequest(ctx, conv.InternalID, jsonValue(t, `{"q":"and again"}`), nil)
		if err != nil {
			return nil, err
		}
		if err := conv.CancelRequest(ctx, conversation.RequestID(second.ID.ExternalRepresentation())); err != nil {
			return nil, err
		}
		active, err := conv.ActiveRequestIDs(ctx)
		if err != nil {
			return nil, err
		}
		want := []conversation.RequestID{conversation.RequestID(first.ID.ExternalRepresentation()), conversation.RequestID(third.ID.ExternalRepresentation())}
		if !slices.Equal(active, want) {
			t.Errorf("active requests %v, want %v", active, want)
		}
		return active, nil
	})
	if err != nil || len(ids) != 2 {
		t.Fatalf("ActiveRequestIDs: %v, %v", ids, err)
	}
}
