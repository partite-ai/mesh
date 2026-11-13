package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	merrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"zombiezen.com/go/sqlite/sqlitex"
)

// clientAgainst returns a remote store client for a test server that answers
// every request with handler.
func clientAgainst(t *testing.T, handler http.HandlerFunc) *remoteStoreClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parsing the server url: %v", err)
	}
	return &remoteStoreClient{baseURL: serverURL.JoinPath("/remotestore/configuration/"), apiToken: "prt_ak_KEY_secret"}
}

func answerStatus(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", code) }
}

// A mesh the cloud doesn't have is sql.ErrNoRows, as it is for a mesh with
// local configuration, so callers answer "not found".
func TestGetMeshNotFoundIsNoRows(t *testing.T) {
	m := &MeshProvider{rsc: clientAgainst(t, answerStatus(http.StatusNotFound))}
	_, _, _, err := m.GetMesh(context.Background(), optional.Of(mesh.ID("cmsh_gone")), optional.Optional[int]{}, optional.Optional[string]{}, optional.Nil[mesh.RouteID]())
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("GetMesh error = %v, want sql.ErrNoRows", err)
	}
}

// A reference the cloud refuses as malformed is a validation error, so callers
// answer 400.
func TestGetMeshBadRequestIsValidation(t *testing.T) {
	m := &MeshProvider{rsc: clientAgainst(t, answerStatus(http.StatusBadRequest))}
	_, _, _, err := m.GetMesh(context.Background(), optional.Of(mesh.ID("not-a-mesh")), optional.Optional[int]{}, optional.Optional[string]{}, optional.Nil[mesh.RouteID]())
	categorized, ok := merrors.AsT[merrors.CategorizedError](err)
	if !ok || categorized.ErrorCategory() != merrors.ErrorCategoryValidation {
		t.Fatalf("GetMesh error = %v, want a validation error", err)
	}
}

// A route is fetched by its ID, and a route the cloud doesn't have is
// sql.ErrNoRows.
func TestGetMeshByARouteNotFoundIsNoRows(t *testing.T) {
	var path string
	m := &MeshProvider{rsc: clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		http.Error(w, "nope", http.StatusNotFound)
	})}
	_, _, _, err := m.GetMesh(context.Background(), optional.Nil[mesh.ID](), optional.Optional[int]{}, optional.Optional[string]{}, optional.Of(mesh.RouteID("crte_1")))
	if path != "/remotestore/configuration/routes/crte_1" {
		t.Fatalf("fetched %s, want the route", path)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("GetMesh error = %v, want sql.ErrNoRows", err)
	}
}

// An API key the cloud doesn't have is sql.ErrNoRows, so the request is
// unauthorized rather than a server error.
func TestAPIKeyNotFoundIsNoRows(t *testing.T) {
	r := &APIKeyResolver{rsc: clientAgainst(t, answerStatus(http.StatusNotFound))}
	if _, err := r.GetAPIKeyExecutorByKid(context.Background(), "KID"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("GetAPIKeyExecutorByKid error = %v, want sql.ErrNoRows", err)
	}
}

// A webhook destination the cloud doesn't have is sql.ErrNoRows, so the
// webhook answers 404.
func TestWebhookDestinationNotFoundIsNoRows(t *testing.T) {
	r := &WebhookDestinationResolver{rsc: clientAgainst(t, answerStatus(http.StatusNotFound))}
	if _, _, err := r.ResolveWebhookDestination(context.Background(), "whd_gone"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("ResolveWebhookDestination error = %v, want sql.ErrNoRows", err)
	}
}

// The executor runs the webhook's work in a write transaction on the mesh's
// database, and commits it only when the work succeeds.
func TestWebhookExecutorCommitsItsWork(t *testing.T) {
	db := scratchDB(t)
	r := &WebhookDestinationResolver{
		db: db,
		rsc: clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(remotestore.WebhookInfo{MeshID: "cmsh_1", InputName: "ask"})
		}),
	}
	execute, _, err := r.ResolveWebhookDestination(context.Background(), "whd_1")
	if err != nil {
		t.Fatalf("ResolveWebhookDestination: %v", err)
	}

	write := func(value string, fail error) error {
		_, err := execute(context.Background(), func(ctx context.Context, meshID optional.Optional[mesh.ID], _ optional.Optional[string], inputName string, _ optional.Optional[mesh.RouteID]) (conversation.RequestID, error) {
			if meshID.Value() != "cmsh_1" || inputName != "ask" {
				t.Errorf("destination = %s %s, want cmsh_1 ask", meshID.Value(), inputName)
			}
			if _, err := db.Exec(ctx, "INSERT INTO marker (value) VALUES (?)", value); err != nil {
				return "", err
			}
			return "rreq_1", fail
		})
		return err
	}
	if err := write("kept", nil); err != nil {
		t.Fatalf("executor: %v", err)
	}
	if err := write("dropped", errors.New("the request failed")); err == nil {
		t.Fatal("executor hid the work's error")
	}

	got, err := tx.DoTx(context.Background(), db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]string, error) {
		var values []string
		for row, err := range db.Query(ctx, "SELECT value FROM marker ORDER BY value") {
			if err != nil {
				return nil, err
			}
			var v string
			if err := row.Scan(&v); err != nil {
				return nil, err
			}
			values = append(values, v)
		}
		return values, nil
	})
	if err != nil {
		t.Fatalf("reading back: %v", err)
	}
	if len(got) != 1 || got[0] != "kept" {
		t.Fatalf("committed values = %v, want only kept", got)
	}
}

// scratchDB is a SQLite database with one table, marker.
func scratchDB(t *testing.T) *tx.DB {
	t.Helper()
	pool, err := sqlitex.NewPool("file:"+t.TempDir()+"/scratch.db", sqlitex.PoolOptions{
		PoolSize:    2,
		PrepareConn: pkgsqlite.InitConnection(pkgsqlite.ConfigureConnection),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	db := tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
	if _, err := tx.DoTx(context.Background(), db, nil, func(ctx context.Context) (struct{}, error) {
		_, err := db.Exec(ctx, "CREATE TABLE marker (value TEXT NOT NULL)")
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("create table: %v", err)
	}
	return db
}
