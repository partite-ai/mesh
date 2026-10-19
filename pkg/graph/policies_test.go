package graph

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/policy"
)

const supportOnlyPolicy = `name: support-only
rules:
  - name: support-meshes
    action: conversation.create
    match: '"support" in mesh.tags["team"]'
    effect: allow
`

func TestCreatePolicyTakesItsNameFromTheDocument(t *testing.T) {
	r, txDB := configTestResolver(t)
	created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Policy, error) {
		return r.Mutation().CreatePolicy(ctx, supportOnlyPolicy)
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "support-only" || created.Document != supportOnlyPolicy {
		t.Errorf("created %q with %q", created.Name, created.Document)
	}

	updated, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Policy, error) {
		return r.Mutation().UpdatePolicy(ctx, created.ID, strings.Replace(supportOnlyPolicy, "support-only", "renamed", 1))
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "renamed" {
		t.Errorf("name after update = %q, want renamed", updated.Name)
	}
}

func TestCreatePolicyRefusesAnInvalidDocument(t *testing.T) {
	r, txDB := configTestResolver(t)
	_, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Policy, error) {
		return r.Mutation().CreatePolicy(ctx, "name: x\nrules:\n  - name: a\n    action: conversation.create\n    match: mesh.nmae == 'x'\n    effect: allow\n")
	})
	if err == nil || !strings.Contains(err.Error(), "undefined field 'nmae'") {
		t.Errorf("err = %v, want one naming the field", err)
	}
}

func TestPolicyWarnings(t *testing.T) {
	r, txDB := configTestResolver(t)
	created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Policy, error) {
		return r.Mutation().CreatePolicy(ctx, "name: guard\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n")
	})
	if err != nil {
		t.Fatal(err)
	}
	warnings, err := r.Policy().Warnings(context.Background(), created)
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "no allow rule") {
		t.Errorf("warnings = %q, %v; want one about the missing allow", warnings, err)
	}
}

// Attaching policies replaces the whole list, and a policy lists what it is
// attached to.
func TestAttachPoliciesToAMesh(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "support")
	var ids []configuration.PolicyID
	for _, name := range []string{"a", "b"} {
		created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Policy, error) {
			return r.Mutation().CreatePolicy(ctx, strings.Replace(supportOnlyPolicy, "support-only", name, 1))
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.ID)
	}

	attached := func(policyIDs []configuration.PolicyID) []string {
		t.Helper()
		policies, err := inTx(t, txDB, func(ctx context.Context) ([]*configuration.Policy, error) {
			var associations []*model.NewPolicyMeshAssociation
			for _, policyID := range policyIDs {
				associations = append(associations, &model.NewPolicyMeshAssociation{PolicyID: policyID})
			}
			if _, err := r.Mutation().UpdateMesh(ctx, meshID, model.UpdateMesh{Policies: graphql.OmittableOf(associations)}); err != nil {
				return nil, err
			}
			mesh, err := r.meshQueries.GetMesh(ctx, meshID)
			if err != nil {
				return nil, err
			}
			return r.Mesh().Policies(ctx, mesh)
		})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, p := range policies {
			names = append(names, p.Name)
		}
		return names
	}
	if got := attached([]configuration.PolicyID{ids[1], ids[0], ids[1]}); strings.Join(got, ",") != "a,b" {
		t.Errorf("attached %v, want a,b", got)
	}
	if got := attached([]configuration.PolicyID{ids[1]}); strings.Join(got, ",") != "b" {
		t.Errorf("attached %v, want b", got)
	}

	meshes, err := inTx(t, txDB, func(ctx context.Context) ([]*configuration.Mesh, error) {
		b, err := r.policyQueries.GetPolicy(ctx, ids[1])
		if err != nil {
			return nil, err
		}
		return r.Policy().Meshes(ctx, b)
	})
	if err != nil || len(meshes) != 1 || meshes[0].ID != meshID {
		t.Errorf("meshes of b = %v, %v; want the mesh", meshes, err)
	}
}

func TestExplainPolicyDecision(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "sales")
	setup, err := inTx(t, txDB, func(ctx context.Context) (*configuration.AccessPoint, error) {
		created, err := r.Mutation().CreatePolicy(ctx, supportOnlyPolicy)
		if err != nil {
			return nil, err
		}
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{
			Name:     "portal",
			Policies: graphql.OmittableOf([]*model.NewPolicyAccessPointAssociation{{PolicyID: created.ID}}),
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	explain := func(caller *model.PolicyCallerInput) *policy.Decision {
		t.Helper()
		explained, err := inTx(t, txDB, func(ctx context.Context) (any, error) {
			return r.Query().ExplainPolicyDecision(ctx, model.PolicyExplainInput{
				Action:              model.PolicyActionConversationCreate,
				MeshID:              graphql.OmittableOf(&meshID),
				Draft:               graphql.OmittableOf(new(true)),
				ConversationTracing: true,
				Caller:              caller,
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		return explained.(*policy.Decision)
	}

	// The mesh isn't the support team's, so the access point allows nothing
	// there. A caller with an API key gets no access point policies.
	if d := explain(&model.PolicyCallerInput{Kind: model.PolicyCallerKindAccessPoint, AccessPointID: graphql.OmittableOf(&setup.ID)}); d.Outcome != policy.Denied || d.Reason != policy.ReasonNoAllow {
		t.Errorf("through the access point: %s %s, want deny no_allow", d.Outcome, d.Reason)
	}
	if d := explain(&model.PolicyCallerInput{Kind: model.PolicyCallerKindAPIKey}); d.Outcome != policy.Allowed {
		t.Errorf("with an API key: %s, want allow", d.Outcome)
	}

	_, err = inTx(t, txDB, func(ctx context.Context) (any, error) {
		return r.Query().ExplainPolicyDecision(ctx, model.PolicyExplainInput{
			Action: model.PolicyActionConversationCreate,
			MeshID: graphql.OmittableOf(&meshID),
			Caller: &model.PolicyCallerInput{Kind: model.PolicyCallerKindAPIKey},
		})
	})
	if err == nil || !strings.Contains(err.Error(), "exactly one of meshVersion") {
		t.Errorf("err = %v, want one asking for a version", err)
	}
}

func TestPolicyDecisionLooksUpARecordedDecision(t *testing.T) {
	txDB := setupTraceDB(t)
	r := &Resolver{policyDecisionQueries: conversation.NewPolicyDecisionQueries(txDB)}
	decision := &policy.Decision{ID: "rpdn_test", Action: policy.ConversationCreate, Outcome: policy.Denied, Rule: "internal"}
	if err := convruntime.NewPolicyDecisionStore(txDB).RecordDecision(context.Background(), decision); err != nil {
		t.Fatal(err)
	}

	lookUp := func(decisionID string) any {
		t.Helper()
		found, err := inTx(t, txDB, func(ctx context.Context) (any, error) {
			return r.Query().PolicyDecision(ctx, decisionID)
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	trace, _ := lookUp("rpdn_test").(json.RawMessage)
	if !strings.Contains(string(trace), `"rule":"internal"`) {
		t.Errorf("trace %s lacks the rule", trace)
	}
	if found := lookUp("rpdn_missing"); found != nil {
		t.Errorf("missing decision = %v, want null", found)
	}
}
