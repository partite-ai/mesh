package rest

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

func setupConversationStore(t *testing.T) (*runtime.ConversationStore, *tx.DB) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/conv.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatal(err)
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
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })

	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	txDB := tx.NewDB(txp)
	return runtime.NewConversationStore(txDB, txp.ChangeNotifier()), txDB
}

// GET /task waits for the next task when every task so far is answered,
// rather than returning one that is answered.
func TestGetTaskWaitsForTheNextTask(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		cs, txDB := setupConversationStore(t)
		conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
			return cs.NewConversation(ctx, "mesh-1", "v1")
		})
		if err != nil {
			t.Fatal(err)
		}
		req, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequest, error) {
			return cs.AddRequest(ctx, conv.InternalID, serializable.VString("hi"), nil)
		})
		if err != nil {
			t.Fatal(err)
		}
		addOutput := func(typ conversation.RequestOutputType, data string, inReplyTo optional.Optional[convdb.ConversationRequestOutputID]) *convdb.ConversationRequestOutput {
			t.Helper()
			out, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequestOutput, error) {
				return cs.AddRequestOutput(ctx, conv.InternalID, req.ID, optional.Optional[convdb.NotificationChannelID]{}, typ, serializable.VString(data), nil, inReplyTo)
			})
			if err != nil {
				t.Fatal(err)
			}
			return out
		}

		first := addOutput(conversation.RequestOutputTypeTask, "first", optional.Optional[convdb.ConversationRequestOutputID]{})
		addOutput(conversation.RequestOutputTypeTaskResponse, "done", optional.Of(first.ID))

		a := &ConversationAPI{db: txDB}
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("request_id", req.ID.ExternalRepresentation())
		result := make(chan response, 1)
		go func() { result <- a.handleGetTask(r, conv) }()
		synctest.Wait()

		second := addOutput(conversation.RequestOutputTypeTask, "second", optional.Optional[convdb.ConversationRequestOutputID]{})
		got, ok := (<-result).(serializableResponse)
		if !ok {
			t.Fatalf("response is %T, want a task", got)
		}
		taskID, _ := serializable.GetMapValue[string](got.data.(serializable.VMap), "task_id")
		if want := conversation.RequestOutputID(second.ID).ExternalRepresentation(); taskID != want {
			t.Errorf("task = %s, want the second task %s", taskID, want)
		}
	})
}

// GET /task answers 504 when no task comes before the wait ends, so the caller
// polls again.
func TestGetTaskSaysPollAgainWhenNoTaskComes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, conv, reqID := setupRunningRequest(t)
		r := httptest.NewRequest("GET", "/?wait_ms=2000", nil)
		r.SetPathValue("request_id", reqID)
		w := httptest.NewRecorder()
		start := time.Now()
		a.handleGetTask(r, conv).WriteResponse(w)
		if w.Code != http.StatusGatewayTimeout || w.Header().Get("Retry-After") != "0" || w.Body.Len() != 0 {
			t.Errorf("status %d, Retry-After %q, %q; want 504, 0, no body", w.Code, w.Header().Get("Retry-After"), w.Body.String())
		}
		if took := time.Since(start); took != 2*time.Second {
			t.Errorf("waited %v, want 2s", took)
		}
	})
}
