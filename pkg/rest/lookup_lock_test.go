package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/boundary"
)

// gatedLookups is a MeshProvider and BoundarySource that stops at each lookup
// until the test lets it go, so a test can see what others can do while a
// request waits on the configuration server.
type gatedLookups struct {
	meshes     MeshProvider
	boundaries fixedBoundaries
	reached    chan string
	proceed    chan struct{}
}

func newGatedLookups(meshes MeshProvider) *gatedLookups {
	return &gatedLookups{meshes: meshes, reached: make(chan string), proceed: make(chan struct{})}
}

func (g *gatedLookups) wait(lookup string) {
	g.reached <- lookup
	<-g.proceed
}

func (g *gatedLookups) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*meshgraph.Graph, error) {
	g.wait("GetMesh")
	return g.meshes.GetMesh(ctx, meshID, meshOrdinal, meshLabel, routeID)
}

func (g *gatedLookups) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	g.wait("ResolveMeshVersion")
	return g.meshes.ResolveMeshVersion(ctx, meshID, meshOrdinal, meshLabel, routeID)
}

func (g *gatedLookups) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*meshgraph.Graph, error) {
	g.wait("GetMeshVersion")
	return g.meshes.GetMeshVersion(ctx, meshVersionID)
}

func (g *gatedLookups) BuildMesh(graph *meshgraph.Graph) (*mesh.Mesh, error) {
	return g.meshes.BuildMesh(graph)
}

func (g *gatedLookups) ResolveBoundaryTarget(ctx context.Context, meshVersionID, routeID, accessPointID string, caller boundary.Caller) (boundary.Mesh, *boundary.Route, boundary.CallerAttributes, []*boundary.Boundary, error) {
	g.wait("ResolveBoundaryTarget")
	return g.boundaries.ResolveBoundaryTarget(ctx, meshVersionID, routeID, accessPointID, caller)
}

// askMesh is a mesh with one intent, ask, that takes a question.
func askMesh(t *testing.T) *mesh.Mesh {
	t.Helper()
	var b mesh.Builder
	agent := b.AddAgentNode("agent", &serializable.TMap{Properties: serializable.TProperties{
		{Name: "question", Type: &serializable.TString{}, Required: true},
	}}, "test agent", "", nil, 0, nil)
	b.AddInput("ask", "ask", agent, &mesh.ResponseDescription{
		Name:        "answer",
		MessageType: &serializable.TMap{Properties: serializable.TProperties{{Name: "text", Type: &serializable.TString{}}}},
	})
	m, err := b.Build(modeltest.NewScript(), externaltool.NewSchemeToolExecutor(nil), inmemory.NewCheckpointer(), droppedWork{}, nil, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// passLookups lets each lookup of a request go once a write of another
// conversation has committed while the request waits on it. It returns the
// lookups passed, once done is closed.
func passLookups(t *testing.T, g *gatedLookups, db *tx.DB, store *runtime.ConversationStore, done <-chan struct{}) []string {
	t.Helper()
	var passed []string
	for {
		select {
		case lookup := <-g.reached:
			committed := make(chan error, 1)
			go func() {
				_, err := tx.DoTx(context.Background(), db, nil, func(ctx context.Context) (*runtime.Conversation, error) {
					return store.NewConversation(ctx, "other", "v1")
				})
				committed <- err
			}()
			select {
			case err := <-committed:
				if err != nil {
					t.Fatalf("a write while the request waited on %s: %v", lookup, err)
				}
			case <-time.After(10 * time.Second):
				// The request is let go, so it ends and the test can clean up.
				go func() {
					g.proceed <- struct{}{}
					for range g.reached {
						g.proceed <- struct{}{}
					}
				}()
				<-done
				t.Fatalf("a write waited on the request's %s lookup", lookup)
			}
			passed = append(passed, lookup)
			g.proceed <- struct{}{}
		case <-done:
			return passed
		}
	}
}

// A request reads its mesh and boundaries outside the write transaction, so
// other writes go on while it waits on the configuration server.
func TestLookupsLeaveWritesFree(t *testing.T) {
	post := func(api http.Handler, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}

	t.Run("a new conversation with a request", func(t *testing.T) {
		store, db := setupConversationStore(t)
		g := newGatedLookups(oneBuiltMesh{askMesh(t)})
		api := NewConversationAPI(db, g, store, nil, g, runtime.NewBoundaryDecisionStore(db))
		done := make(chan struct{})
		var w *httptest.ResponseRecorder
		go func() {
			defer close(done)
			w = post(api, "/conversations", `{"mesh":{"id":"m1","latest":true},"input":{"question":"hi"}}`)
		}()
		passed := passLookups(t, g, db, store, done)
		if w.Code != http.StatusCreated {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		if want := []string{"GetMesh", "ResolveBoundaryTarget", "ResolveBoundaryTarget"}; !reflect.DeepEqual(passed, want) {
			t.Errorf("lookups %v, want %v", passed, want)
		}
	})

	t.Run("a request", func(t *testing.T) {
		store, db := setupConversationStore(t)
		g := newGatedLookups(oneBuiltMesh{askMesh(t)})
		api := NewConversationAPI(db, g, store, nil, g, runtime.NewBoundaryDecisionStore(db))
		convo, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (*runtime.Conversation, error) {
			return store.NewConversation(ctx, "m1", "v1")
		})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		var w *httptest.ResponseRecorder
		go func() {
			defer close(done)
			w = post(api, "/conversations/"+convo.ID()+"/requests", `{"input":{"question":"hi"}}`)
		}()
		passed := passLookups(t, g, db, store, done)
		if w.Code != http.StatusCreated {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
		if want := []string{"GetMeshVersion", "ResolveBoundaryTarget"}; !reflect.DeepEqual(passed, want) {
			t.Errorf("lookups %v, want %v", passed, want)
		}
	})

	t.Run("an AG-UI run", func(t *testing.T) {
		store, db := setupConversationStore(t)
		g := newGatedLookups(oneBuiltMesh{askMesh(t)})
		api := NewAGUIAPI(db, g, store, g, runtime.NewBoundaryDecisionStore(db))
		done := make(chan struct{})
		var err error
		go func() {
			defer close(done)
			_, err = api.startRun(httptest.NewRequest(http.MethodPost, "/agui/meshes/m1", nil), pathTarget{meshID: optional.Of(mesh.ID("m1"))},
				&aguiRunInput{ThreadID: "thread-1", RunID: "run", ForwardedProps: json.RawMessage(`{"input":{"question":"hi"}}`)}, &newConversationSettings{}, nil)
		}()
		passed := passLookups(t, g, db, store, done)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"GetMesh", "ResolveBoundaryTarget", "ResolveBoundaryTarget"}; !reflect.DeepEqual(passed, want) {
			t.Errorf("lookups %v, want %v", passed, want)
		}
	})

	t.Run("an AG-UI run on a route, of a thread with a conversation", func(t *testing.T) {
		store, db := setupConversationStore(t)
		g := newGatedLookups(oneBuiltMesh{askMesh(t)})
		api := NewAGUIAPI(db, g, store, g, runtime.NewBoundaryDecisionStore(db))
		if _, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (*runtime.Conversation, error) {
			return store.NewConversation(ctx, "m1", "v1", runtime.WithExternalID("thread-1"))
		}); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		var err error
		go func() {
			defer close(done)
			_, err = api.startRun(httptest.NewRequest(http.MethodPost, "/agui/routes/r1", nil), pathTarget{routeID: optional.Of(mesh.RouteID("r1"))},
				&aguiRunInput{ThreadID: "thread-1", RunID: "run", ForwardedProps: json.RawMessage(`{"input":{"question":"hi"}}`)}, &newConversationSettings{}, nil)
		}()
		passed := passLookups(t, g, db, store, done)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"ResolveMeshVersion", "GetMeshVersion", "ResolveBoundaryTarget"}; !reflect.DeepEqual(passed, want) {
			t.Errorf("lookups %v, want %v", passed, want)
		}
	})

	t.Run("an MCP tool call", func(t *testing.T) {
		store, db := setupConversationStore(t)
		g := newGatedLookups(oneBuiltMesh{askMesh(t)})
		api := NewMCPAPI(db, g, store, g, runtime.NewBoundaryDecisionStore(db))
		done := make(chan struct{})
		var result map[string]any
		var msg string
		go func() {
			defer close(done)
			result, msg = postMCP(t, api, "m1", "tools/call", map[string]any{"name": "ask", "arguments": map[string]any{"question": "hi"}})
		}()
		passed := passLookups(t, g, db, store, done)
		if msg != "" || result["status"] != "working" {
			t.Fatalf("tools/call = %v %s, want a working task", result, msg)
		}
		if want := []string{"GetMesh", "ResolveBoundaryTarget", "ResolveBoundaryTarget", "ResolveBoundaryTarget"}; !reflect.DeepEqual(passed, want) {
			t.Errorf("lookups %v, want %v", passed, want)
		}
	})
}
