package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/policy"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/optional"
)

// oneMeshVersion is a MeshProvider with one mesh version and no intents.
type oneMeshVersion struct{}

func (oneMeshVersion) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error) {
	return "m1", nil, "v1", nil
}

func (oneMeshVersion) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*mesh.Mesh, error) {
	return nil, nil
}

// fixedPolicies is a policy source with the same policies for every target.
type fixedPolicies struct {
	mesh, accessPoint []*policy.Policy
}

func (f fixedPolicies) ResolvePolicyTarget(ctx context.Context, meshVersionID, routeID, accessPointID string) (policy.Mesh, *policy.Route, []policy.Set, error) {
	sets := []policy.Set{{SetRef: policy.SetRef{Kind: "mesh", ID: "m1"}, Policies: f.mesh}}
	if accessPointID != "" {
		sets = append(sets, policy.Set{SetRef: policy.SetRef{Kind: "access_point", ID: accessPointID}, Policies: f.accessPoint})
	}
	return policy.Mesh{ID: "m1", Name: "support"}, nil, sets, nil
}

func parsedPolicy(t *testing.T, document string) *policy.Policy {
	t.Helper()
	parsed, err := policy.Parse("p", document)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestPolicyRefusals(t *testing.T) {
	noInternalTags := parsedPolicy(t, `name: no-internal-tags
rules:
  - name: all
    action: conversation.create
    effect: allow
  - name: internal
    action: conversation.create
    when: conversation.tags.exists(t, t.startsWith("internal."))
    effect: deny
    message: Tags starting with internal. are reserved.
`)
	allowNothing := parsedPolicy(t, "name: nothing\nrules:\n  - name: other\n    action: conversation.create\n    match: mesh.name == 'other'\n    effect: allow\n")

	for name, tc := range map[string]struct {
		source     fixedPolicies
		caller     *policy.Caller
		body       string
		wantStatus int
		wantDetail string
		wantRule   bool
	}{
		"no policies": {
			body:       `{"mesh":{"id":"m1","draft":true}}`,
			wantStatus: http.StatusCreated,
		},
		"a deny rule": {
			source:     fixedPolicies{mesh: []*policy.Policy{noInternalTags}},
			body:       `{"mesh":{"id":"m1","draft":true},"tags":[{"name":"internal.x","value":"1"}]}`,
			wantStatus: http.StatusForbidden,
			wantDetail: "Tags starting with internal. are reserved.",
			wantRule:   true,
		},
		"a deny rule through an access point": {
			source:     fixedPolicies{mesh: []*policy.Policy{noInternalTags}},
			caller:     &policy.Caller{Kind: policy.CallerAccessPoint, AccessPointID: "ap1"},
			body:       `{"mesh":{"id":"m1","draft":true},"tags":[{"name":"internal.x","value":"1"}]}`,
			wantStatus: http.StatusForbidden,
			wantDetail: "Tags starting with internal. are reserved.",
		},
		"no allow at the access point": {
			source:     fixedPolicies{accessPoint: []*policy.Policy{allowNothing}},
			caller:     &policy.Caller{Kind: policy.CallerAccessPoint, AccessPointID: "ap1"},
			body:       `{"mesh":{"id":"m1","draft":true}}`,
			wantStatus: http.StatusForbidden,
			wantDetail: "no policy allows this",
		},
		"access point policies don't apply to an API key": {
			source:     fixedPolicies{accessPoint: []*policy.Policy{allowNothing}},
			body:       `{"mesh":{"id":"m1","draft":true}}`,
			wantStatus: http.StatusCreated,
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, db := setupConversationStore(t)
			decisions := runtime.NewPolicyDecisionStore(db)
			api := NewConversationAPI(db, oneMeshVersion{}, store, nil, tc.source, decisions)

			r := httptest.NewRequest(http.MethodPost, "/conversations", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			if tc.caller != nil {
				r = r.WithContext(policy.WithCaller(r.Context(), *tc.caller))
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
