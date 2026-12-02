package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/optional"
)

// oneMeshVersion is a MeshProvider with one mesh version and no intents.
type oneMeshVersion struct{}

func (oneMeshVersion) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*meshgraph.Graph, error) {
	return &meshgraph.Graph{MeshID: "m1", VersionID: "v1"}, nil
}

func (oneMeshVersion) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	return "m1", "v1", nil
}

func (oneMeshVersion) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*meshgraph.Graph, error) {
	return &meshgraph.Graph{MeshID: "m1", VersionID: meshVersionID}, nil
}

func (oneMeshVersion) BuildMesh(*meshgraph.Graph) (*mesh.Mesh, error) {
	return nil, nil
}

// fixedBoundaries is a boundary source with the same boundaries for every target.
type fixedBoundaries struct {
	mesh, accessPoint []*boundary.Boundary
}

func (f fixedBoundaries) ResolveBoundaryTarget(ctx context.Context, meshVersionID, routeID, accessPointID string, caller boundary.Caller) (boundary.Mesh, *boundary.Route, boundary.CallerAttributes, []*boundary.Boundary, error) {
	boundaries := f.mesh
	if accessPointID != "" {
		boundaries = append(slices.Clone(boundaries), f.accessPoint...)
	}
	return boundary.Mesh{ID: "m1", Name: "support"}, nil, boundary.NewCallerAttributes(caller, accessPointID, nil), boundaries, nil
}

func compiledBoundary(t *testing.T, definition *boundary.Definition) *boundary.Boundary {
	t.Helper()
	compiled, err := boundary.Compile("p", definition)
	if err != nil {
		t.Fatal(err)
	}
	return compiled
}

func TestBoundaryRefusals(t *testing.T) {
	noInternalTags := compiledBoundary(t, &boundary.Definition{
		Name: "no-internal-tags",
		Rules: []boundary.RuleDefinition{{
			Name:    "internal",
			Action:  boundary.ConversationCreate,
			When:    `conversation.tags.exists(t, t.startsWith("internal."))`,
			Effect:  boundary.Deny,
			Message: "Tags starting with internal. are reserved.",
		}},
	})
	refuseAll := compiledBoundary(t, &boundary.Definition{
		Name:  "nothing",
		Rules: []boundary.RuleDefinition{{Name: "everything", Action: boundary.ConversationCreate, Effect: boundary.Deny}},
	})

	for name, tc := range map[string]struct {
		source     fixedBoundaries
		caller     *boundary.Caller
		body       string
		wantStatus int
		wantDetail string
		wantRule   bool
	}{
		"no boundaries": {
			body:       `{"mesh":{"id":"m1","latest":true}}`,
			wantStatus: http.StatusCreated,
		},
		"a deny rule": {
			source:     fixedBoundaries{mesh: []*boundary.Boundary{noInternalTags}},
			body:       `{"mesh":{"id":"m1","latest":true},"tags":[{"name":"internal.x","value":"1"}]}`,
			wantStatus: http.StatusForbidden,
			wantDetail: "Tags starting with internal. are reserved.",
			wantRule:   true,
		},
		"a deny rule through an access point": {
			source:     fixedBoundaries{mesh: []*boundary.Boundary{noInternalTags}},
			caller:     &boundary.Caller{Kind: boundary.CallerAccessPoint, AccessPointID: "ap1"},
			body:       `{"mesh":{"id":"m1","latest":true},"tags":[{"name":"internal.x","value":"1"}]}`,
			wantStatus: http.StatusForbidden,
			wantDetail: "Tags starting with internal. are reserved.",
		},
		"a rule with no message at the access point": {
			source:     fixedBoundaries{accessPoint: []*boundary.Boundary{refuseAll}},
			caller:     &boundary.Caller{Kind: boundary.CallerAccessPoint, AccessPointID: "ap1"},
			body:       `{"mesh":{"id":"m1","latest":true}}`,
			wantStatus: http.StatusForbidden,
			wantDetail: "a boundary does not allow this",
		},
		"access point boundaries don't apply to an API key": {
			source:     fixedBoundaries{accessPoint: []*boundary.Boundary{refuseAll}},
			body:       `{"mesh":{"id":"m1","latest":true}}`,
			wantStatus: http.StatusCreated,
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, db := setupConversationStore(t)
			decisions := runtime.NewBoundaryDecisionStore(db)
			api := NewConversationAPI(db, oneMeshVersion{}, store, nil, tc.source, decisions)

			r := httptest.NewRequest(http.MethodPost, "/conversations", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			if tc.caller != nil {
				r = r.WithContext(boundary.WithCaller(r.Context(), *tc.caller))
			}
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			if w.Code != tc.wantStatus {
				t.Fatalf("status %d: %s; want %d", w.Code, w.Body, tc.wantStatus)
			}
			if w.Code != http.StatusForbidden {
				return
			}

			var problem map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
				t.Fatal(err)
			}
			if problem["detail"] != tc.wantDetail {
				t.Errorf("detail = %v", problem["detail"])
			}
			if _, named := problem["rule"]; named != tc.wantRule {
				t.Errorf("problem %v names the rule: %v, want %v", problem, named, tc.wantRule)
			}
			id, _ := problem["decision_id"].(string)
			trace, err := decisions.GetDecision(context.Background(), id)
			if err != nil {
				t.Fatalf("decision %q: %v", id, err)
			}
			if !strings.Contains(string(trace), id) {
				t.Errorf("trace %s lacks its decision ID", trace)
			}
		})
	}
}

// leavingClient is a client that goes away as soon as the response starts,
// which cancels the request's context.
type leavingClient struct {
	*httptest.ResponseRecorder
	leave context.CancelFunc
}

func (c leavingClient) WriteHeader(status int) {
	c.ResponseRecorder.WriteHeader(status)
	c.leave()
}

// A refusal is kept for an admin to look up by the decision ID the client was
// given, even when the client has gone by the time the request is served.
func TestARefusalIsKeptWhenTheClientLeaves(t *testing.T) {
	refuseAll := compiledBoundary(t, &boundary.Definition{
		Name:  "nothing",
		Rules: []boundary.RuleDefinition{{Name: "everything", Action: boundary.ConversationCreate, Effect: boundary.Deny}},
	})
	store, db := setupConversationStore(t)
	decisions := runtime.NewBoundaryDecisionStore(db)
	api := NewConversationAPI(db, oneMeshVersion{}, store, nil, fixedBoundaries{mesh: []*boundary.Boundary{refuseAll}}, decisions)

	ctx, leave := context.WithCancel(t.Context())
	r := httptest.NewRequest(http.MethodPost, "/conversations", strings.NewReader(`{"mesh":{"id":"m1","latest":true}}`)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	w := leavingClient{ResponseRecorder: httptest.NewRecorder(), leave: leave}
	api.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status %d: %s; want 403", w.Code, w.Body)
	}
	var problem struct {
		DecisionID string `json:"decision_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if _, err := decisions.GetDecision(t.Context(), problem.DecisionID); err != nil {
		t.Errorf("decision %q, which the client was told of: %v", problem.DecisionID, err)
	}
}

// unansweringStore is a decision store that answers only once its context
// ends.
type unansweringStore struct{}

func (unansweringStore) RecordDecision(ctx context.Context, decision *boundary.Decision) error {
	<-ctx.Done()
	return ctx.Err()
}

// A store that doesn't answer holds a served request for a second at most.
func TestRecordingDecisionsGivesUpAfterASecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		handler := recordDecisions(unansweringStore{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = decisionRecorderFromContext(r.Context()).RecordDecision(r.Context(), &boundary.Decision{ID: "d1"})
			_ = decisionRecorderFromContext(r.Context()).RecordDecision(r.Context(), &boundary.Decision{ID: "d2"})
		}))
		start := time.Now()
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/conversations", nil))
		if waited := time.Since(start); waited != time.Second {
			t.Errorf("recording two decisions waited %s, want 1s", waited)
		}
	})
}

// A conversation is created with the tags and tracing the boundaries'
// modifications set, whatever the client asked for.
func TestAConversationGetsTheTagsModificationsMake(t *testing.T) {
	stamp := compiledBoundary(t, &boundary.Definition{
		Name: "stamp",
		Modifications: []boundary.ModificationDefinition{{
			Name:       "team-from-token",
			Action:     boundary.ConversationCreate,
			SetTags:    map[string]string{"team": "caller.claims.team"},
			SetTracing: "false",
		}},
	})
	store, db := setupConversationStore(t)
	api := NewConversationAPI(db, oneMeshVersion{}, store, nil, fixedBoundaries{accessPoint: []*boundary.Boundary{stamp}}, runtime.NewBoundaryDecisionStore(db))

	r := httptest.NewRequest(http.MethodPost, "/conversations", strings.NewReader(`{"mesh":{"id":"m1","latest":true},"tags":[{"name":"team","value":"support"},{"name":"topic","value":"billing"}]}`))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(boundary.WithCaller(r.Context(), boundary.Caller{Kind: boundary.CallerAccessPoint, AccessPointID: "ap1", Claims: map[string]any{"team": "sales"}}))
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var created struct {
		ID   string       `json:"id"`
		Tags []common.Tag `json:"tags"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if want := []common.Tag{{Name: "team", Value: "sales"}, {Name: "topic", Value: "billing"}}; !reflect.DeepEqual(created.Tags, want) {
		t.Errorf("tags = %v, want %v", created.Tags, want)
	}
	stored, err := tx.DoTx(context.Background(), db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*runtime.Conversation, error) {
		return store.Get(ctx, created.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored.ConversationTracingEnabled {
		t.Error("the conversation is traced, want tracing off as the modification set")
	}
}

// A new conversation with no input has no request whose events could be
// streamed, so a POST that asks for a stream is refused, and makes nothing: the
// same POST asking for JSON then works with the same external ID.
func TestAStreamOfANewConversationWithNoInputMakesNothing(t *testing.T) {
	store, db := setupConversationStore(t)
	api := NewConversationAPI(db, oneMeshVersion{}, store, nil, fixedBoundaries{}, runtime.NewBoundaryDecisionStore(db))
	post := func(accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/conversations", strings.NewReader(`{"mesh":{"id":"m1","latest":true},"external_id":"thread-1"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}

	for _, accept := range []string{"text/event-stream", "application/jsonl"} {
		if w := post(accept); w.Code != http.StatusNotAcceptable {
			t.Fatalf("%s: status %d: %s, want 406", accept, w.Code, w.Body)
		}
	}
	if w := post("application/json"); w.Code != http.StatusCreated {
		t.Fatalf("the same POST asking for JSON: status %d: %s, want 201", w.Code, w.Body)
	}
}
