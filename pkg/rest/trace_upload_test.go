package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/modelg"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	tracemigrations "github.com/partite-ai/mesh/pkg/datastore/trace/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
)

// setupTraceDB returns a trace database with one trace, of conversation_1.
func setupTraceDB(t *testing.T) *tx.DB {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)
	dbURL := "file:" + t.TempDir() + "/trace.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracemigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatal(err)
	}
	migrator.Close()
	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize:    4,
		PrepareConn: pkgsqlite.InitConnection(pkgsqlite.ConfigureConnection, pkgsqlite.RegisterCustomFunctions),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	db := tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))

	_, err = tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
		snapshot, err := trace.NewTraceSnapshotQueries(db).CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
			Name: "mesh", MeshID: "mesh_1", MeshVersionID: "mshv_1", MeshConfig: json.RawMessage(`{}`), Hash: "hash",
		})
		if err != nil {
			return struct{}{}, err
		}
		_, err = trace.NewTraceQueries(db).CreateTrace(ctx, &trace.TraceCreateParams{
			ConversationID: "conversation_1", SnapshotID: snapshot.ID, CreatedAt: time.Now(),
		})
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func postTraceUpload(api *TraceUploadAPI, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/traces/upload", strings.NewReader(body)))
	return w
}

// POST /traces/upload queues the traces of the conversations it names, and
// answers how many rows it queued for each.
func TestTraceUploadQueuesTheNamedConversations(t *testing.T) {
	api := NewTraceUploadAPI(setupTraceDB(t), true)

	w := postTraceUpload(api, `{"conversation_ids":["conversation_1"]}`)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"conversations":[{"conversation_id":"conversation_1","rows":1}]}` {
		t.Errorf("POST /traces/upload = %d %s", w.Code, w.Body)
	}
	w = postTraceUpload(api, `{"conversation_ids":["conversation_1"]}`)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"conversations":[{"conversation_id":"conversation_1","rows":0}]}` {
		t.Errorf("POST /traces/upload again = %d %s, want nothing more queued", w.Code, w.Body)
	}
	if w := postTraceUpload(api, `{"conversation_ids":["conversation_2"]}`); w.Code != http.StatusNotFound {
		t.Errorf("POST /traces/upload of a conversation with no trace = %d %s, want 404", w.Code, w.Body)
	}
}

// With no conversations named, every trace is queued.
func TestTraceUploadQueuesEveryTrace(t *testing.T) {
	api := NewTraceUploadAPI(setupTraceDB(t), true)
	w := postTraceUpload(api, ``)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"conversations":[{"conversation_id":"conversation_1","rows":1}]}` {
		t.Errorf("POST /traces/upload = %d %s", w.Code, w.Body)
	}
}

// A mesh that doesn't upload traces refuses to queue them.
func TestTraceUploadRefusesWhenDisabled(t *testing.T) {
	api := NewTraceUploadAPI(setupTraceDB(t), false)
	if w := postTraceUpload(api, `{}`); w.Code != http.StatusConflict {
		t.Errorf("POST /traces/upload = %d %s, want 409", w.Code, w.Body)
	}
}
