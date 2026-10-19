package graph

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

const supportOnlyBoundary = `name: support-only
rules:
  - name: support-meshes-only
    action: conversation.create
    match: '!("support" in mesh.tags["team"])'
    effect: deny
`

func TestCreateBoundaryTakesItsNameFromTheDocument(t *testing.T) {
	r, txDB := configTestResolver(t)
	created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().CreateBoundary(ctx, supportOnlyBoundary)
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "support-only" || created.Document != supportOnlyBoundary {
		t.Errorf("created %q with %q", created.Name, created.Document)
	}

	updated, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().UpdateBoundary(ctx, created.ID, strings.Replace(supportOnlyBoundary, "support-only", "renamed", 1))
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "renamed" {
		t.Errorf("name after update = %q, want renamed", updated.Name)
	}
}

func TestCreateBoundaryRefusesAnInvalidDocument(t *testing.T) {
	r, txDB := configTestResolver(t)
	_, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().CreateBoundary(ctx, "name: x\nrules:\n  - name: a\n    action: conversation.create\n    match: mesh.nmae == 'x'\n    effect: deny\n")
	})
	if err == nil || !strings.Contains(err.Error(), "undefined field 'nmae'") {
		t.Errorf("err = %v, want one naming the field", err)
	}
}

// A stored boundary that no longer parses, as one saved before a rule of the
// language changed, warns why.
func TestBoundaryWarnings(t *testing.T) {
	r, txDB := configTestResolver(t)
	stored, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.boundaryQueries.CreateBoundary(ctx, "guard", "name: guard\nrules:\n  - name: a\n    action: request.create\n    effect: allow\n")
	})
	if err != nil {
		t.Fatal(err)
	}
	warnings, err := r.Boundary().Warnings(context.Background(), stored)
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "effect must be deny") {
		t.Errorf("warnings = %q, %v; want one about the effect", warnings, err)
	}
}

// Attaching boundaries replaces the whole list, and a boundary lists what it is
// attached to.
func TestAttachBoundariesToAMesh(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "support")
	var ids []configuration.BoundaryID
	for _, name := range []string{"a", "b"} {
		created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
			return r.Mutation().CreateBoundary(ctx, strings.Replace(supportOnlyBoundary, "support-only", name, 1))
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.ID)
	}

	attached := func(boundaryIDs []configuration.BoundaryID) []string {
		t.Helper()
		boundaries, err := inTx(t, txDB, func(ctx context.Context) ([]*configuration.Boundary, error) {
			var associations []*model.NewBoundaryMeshAssociation
			for _, boundaryID := range boundaryIDs {
				associations = append(associations, &model.NewBoundaryMeshAssociation{BoundaryID: boundaryID})
			}
			if _, err := r.Mutation().UpdateMesh(ctx, meshID, model.UpdateMesh{Boundaries: graphql.OmittableOf(associations)}); err != nil {
				return nil, err
			}
			mesh, err := r.meshQueries.GetMesh(ctx, meshID)
			if err != nil {
				return nil, err
			}
			return r.Mesh().Boundaries(ctx, mesh)
		})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, p := range boundaries {
			names = append(names, p.Name)
		}
		return names
	}
	if got := attached([]configuration.BoundaryID{ids[1], ids[0], ids[1]}); strings.Join(got, ",") != "a,b" {
		t.Errorf("attached %v, want a,b", got)
	}
	if got := attached([]configuration.BoundaryID{ids[1]}); strings.Join(got, ",") != "b" {
		t.Errorf("attached %v, want b", got)
	}

	meshes, err := inTx(t, txDB, func(ctx context.Context) ([]*configuration.Mesh, error) {
		b, err := r.boundaryQueries.GetBoundary(ctx, ids[1])
		if err != nil {
			return nil, err
		}
		return r.Boundary().Meshes(ctx, b)
	})
	if err != nil || len(meshes) != 1 || meshes[0].ID != meshID {
		t.Errorf("meshes of b = %v, %v; want the mesh", meshes, err)
	}
}

func TestExplainBoundaryDecision(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "sales")
	setup, err := inTx(t, txDB, func(ctx context.Context) (*configuration.AccessPoint, error) {
		created, err := r.Mutation().CreateBoundary(ctx, supportOnlyBoundary)
		if err != nil {
			return nil, err
		}
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{
			Name:       "portal",
			Boundaries: graphql.OmittableOf([]*model.NewBoundaryAccessPointAssociation{{BoundaryID: created.ID}}),
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	explain := func(accessPointID *configuration.AccessPointID, caller *model.BoundaryCallerInput) *boundary.Decision {
		t.Helper()
		explained, err := inTx(t, txDB, func(ctx context.Context) (any, error) {
			return r.Query().ExplainBoundaryDecision(ctx, model.BoundaryExplainInput{
				Action:              model.BoundaryActionConversationCreate,
				MeshID:              graphql.OmittableOf(&meshID),
				Draft:               graphql.OmittableOf(new(true)),
				ConversationTracing: true,
				AccessPointID:       graphql.OmittableOf(accessPointID),
				Caller:              graphql.OmittableOf(caller),
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		return explained.(*boundary.Decision)
	}

	// The mesh isn't the support team's, so the access point's boundary
	// refuses. A caller with an API key gets no access point boundaries.
	if d := explain(&setup.ID, &model.BoundaryCallerInput{Kind: model.BoundaryCallerKindAccessPoint}); d.Outcome != boundary.Denied || d.Rule != "support-meshes-only" {
		t.Errorf("through the access point: %s by %q, want deny by support-meshes-only", d.Outcome, d.Rule)
	}
	if d := explain(nil, &model.BoundaryCallerInput{Kind: model.BoundaryCallerKindAPIKey}); d.Outcome != boundary.Allowed {
		t.Errorf("with an API key: %s, want allow", d.Outcome)
	}

	_, err = inTx(t, txDB, func(ctx context.Context) (any, error) {
		return r.Query().ExplainBoundaryDecision(ctx, model.BoundaryExplainInput{
			Action: model.BoundaryActionConversationCreate,
			MeshID: graphql.OmittableOf(&meshID),
		})
	})
	if err == nil || !strings.Contains(err.Error(), "exactly one of meshVersion") {
		t.Errorf("err = %v, want one asking for a version", err)
	}
}

func TestBoundaryDecisionLooksUpARecordedDecision(t *testing.T) {
	txDB := setupTraceDB(t)
	r := &Resolver{boundaryDecisionQueries: conversation.NewBoundaryDecisionQueries(txDB)}
	decision := &boundary.Decision{ID: "rbpd_test", Action: boundary.ConversationCreate, Outcome: boundary.Denied, Rule: "internal"}
	if err := convruntime.NewBoundaryDecisionStore(txDB).RecordDecision(context.Background(), decision); err != nil {
		t.Fatal(err)
	}

	lookUp := func(decisionID string) any {
		t.Helper()
		found, err := inTx(t, txDB, func(ctx context.Context) (any, error) {
			return r.Query().BoundaryDecision(ctx, decisionID)
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	trace, _ := lookUp("rbpd_test").(json.RawMessage)
	if !strings.Contains(string(trace), `"rule":"internal"`) {
		t.Errorf("trace %s lacks the rule", trace)
	}
	if found := lookUp("rbpd_missing"); found != nil {
		t.Errorf("missing decision = %v, want null", found)
	}
}
