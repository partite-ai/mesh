package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/optional"
)

func strOf(value string) graphql.Omittable[*string] {
	return graphql.OmittableOf(&value)
}

// supportOnly is a boundary named name that refuses conversations on meshes
// not tagged team:support.
func supportOnly(name string) model.NewBoundary {
	return model.NewBoundary{
		Name: name,
		Rules: graphql.OmittableOf([]*model.BoundaryRuleInput{{
			Name:   "support-meshes-only",
			Action: model.BoundaryActionConversationCreate,
			When:   strOf(`!("support" in mesh.tags["team"])`),
			Effect: model.BoundaryEffectDeny,
		}}),
	}
}

// A boundary is saved as its rules and modifications, read back in the order
// they were written; an update changes only what it gives.
func TestCreateAndUpdateABoundary(t *testing.T) {
	r, txDB := configTestResolver(t)
	input := supportOnly("support-only")
	input.Description = strOf("Keeps callers on support meshes.")
	input.Modifications = graphql.OmittableOf([]*model.BoundaryModificationInput{
		{
			Name:    "tag-source",
			Action:  model.BoundaryActionConversationCreate,
			SetTags: graphql.OmittableOf([]*model.BoundaryNamedExpressionInput{{Name: "source", Expression: `"portal"`}}),
		},
		{
			Name:         "euros",
			Action:       model.BoundaryActionToolCall,
			When:         strOf(`tool.name == "refund"`),
			SetArguments: graphql.OmittableOf([]*model.BoundaryNamedExpressionInput{{Name: "currency", Expression: `"EUR"`}}),
		},
	})
	created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().CreateBoundary(ctx, input)
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "support-only" || created.Description.Value() != "Keeps callers on support meshes." {
		t.Errorf("created %+v", created)
	}

	read := func(stored *configuration.Boundary) ([]*model.BoundaryRule, []*model.BoundaryModification) {
		t.Helper()
		rules, err := inTx(t, txDB, func(ctx context.Context) ([]*model.BoundaryRule, error) {
			return r.Boundary().Rules(ctx, stored)
		})
		if err != nil {
			t.Fatal(err)
		}
		modifications, err := inTx(t, txDB, func(ctx context.Context) ([]*model.BoundaryModification, error) {
			return r.Boundary().Modifications(ctx, stored)
		})
		if err != nil {
			t.Fatal(err)
		}
		return rules, modifications
	}
	rules, modifications := read(created)
	if len(rules) != 1 || rules[0].Name != "support-meshes-only" || rules[0].Effect != model.BoundaryEffectDeny || rules[0].When == nil {
		t.Errorf("rules = %+v", rules)
	}
	if len(modifications) != 2 || modifications[0].Name != "tag-source" || modifications[1].Name != "euros" {
		t.Fatalf("modifications = %+v, want tag-source then euros", modifications)
	}
	if tags := modifications[0].SetTags; len(tags) != 1 || tags[0].Name != "source" || tags[0].Expression != `"portal"` {
		t.Errorf("tag-source sets %+v", tags)
	}
	if arguments := modifications[1].SetArguments; len(arguments) != 1 || arguments[0].Name != "currency" {
		t.Errorf("euros sets %+v", arguments)
	}

	renamed, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().UpdateBoundary(ctx, created.ID, model.UpdateBoundary{Name: strOf("renamed")})
	})
	if err != nil {
		t.Fatal(err)
	}
	if rules, modifications := read(renamed); renamed.Name != "renamed" || len(rules) != 1 || len(modifications) != 2 {
		t.Errorf("after renaming: %q with %d rules and %d modifications, want them kept", renamed.Name, len(rules), len(modifications))
	}

	cleared, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().UpdateBoundary(ctx, created.ID, model.UpdateBoundary{
			Modifications: graphql.OmittableOf([]*model.BoundaryModificationInput{}),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if rules, modifications := read(cleared); len(rules) != 1 || len(modifications) != 0 {
		t.Errorf("after clearing modifications: %d rules and %d modifications, want 1 and 0", len(rules), len(modifications))
	}
}

func TestCreateBoundaryRefusesAnInvalidBoundary(t *testing.T) {
	r, txDB := configTestResolver(t)
	invalid := supportOnly("x")
	invalid.Rules.Value()[0].When = strOf("mesh.nmae == 'x'")
	duplicate := supportOnly("y")
	duplicate.Modifications = graphql.OmittableOf([]*model.BoundaryModificationInput{{
		Name:   "twice",
		Action: model.BoundaryActionConversationCreate,
		SetTags: graphql.OmittableOf([]*model.BoundaryNamedExpressionInput{
			{Name: "source", Expression: `"a"`},
			{Name: "source", Expression: `"b"`},
		}),
	}})
	for want, input := range map[string]model.NewBoundary{
		"undefined field 'nmae'": invalid,
		"sets source twice":      duplicate,
	} {
		_, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
			return r.Mutation().CreateBoundary(ctx, input)
		})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want one naming %q", err, want)
		}
	}
}

// A stored boundary that is no longer valid, as one saved before a rule of
// the language changed, warns why.
func TestBoundaryWarnings(t *testing.T) {
	r, txDB := configTestResolver(t)
	stored, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		created, err := r.boundaryQueries.CreateBoundary(ctx, "guard", optional.Uninitialized[string](), false)
		if err != nil {
			return nil, err
		}
		return created, r.boundaryDefinitions.Write(ctx, created.ID, &boundary.Definition{
			Name:  "guard",
			Rules: []boundary.RuleDefinition{{Name: "a", Action: boundary.RequestCreate, Effect: "allow"}},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	warnings, err := inTx(t, txDB, func(ctx context.Context) ([]string, error) {
		return r.Boundary().Warnings(ctx, stored)
	})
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
			return r.Mutation().CreateBoundary(ctx, supportOnly(name))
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
		created, err := r.Mutation().CreateBoundary(ctx, supportOnly("support-only"))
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

	explain := func(accessPointID *configuration.AccessPointID, caller *model.BoundaryCallerInput) *model.BoundaryDecision {
		t.Helper()
		explained, err := inTx(t, txDB, func(ctx context.Context) (*model.BoundaryDecision, error) {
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
		return explained
	}

	// The mesh isn't the support team's, so the access point's boundary
	// refuses. A caller with an API key gets no access point boundaries.
	if d := explain(&setup.ID, &model.BoundaryCallerInput{Kind: model.BoundaryCallerKindAccessPoint}); d.Outcome != model.BoundaryDecisionOutcomeDeny || d.Rule == nil || *d.Rule != "support-meshes-only" {
		t.Errorf("through the access point: %+v, want deny by support-meshes-only", d)
	}
	if d := explain(nil, &model.BoundaryCallerInput{Kind: model.BoundaryCallerKindAPIKey}); d.Outcome != model.BoundaryDecisionOutcomeAllow {
		t.Errorf("with an API key: %s, want allow", d.Outcome)
	}

	_, err = inTx(t, txDB, func(ctx context.Context) (*model.BoundaryDecision, error) {
		return r.Query().ExplainBoundaryDecision(ctx, model.BoundaryExplainInput{
			Action: model.BoundaryActionConversationCreate,
			MeshID: graphql.OmittableOf(&meshID),
		})
	})
	if err == nil || !strings.Contains(err.Error(), "exactly one of meshVersion") {
		t.Errorf("err = %v, want one asking for a version", err)
	}
}

// Explaining a tool looks up its connection's name from its ID, as a running
// conversation does.
func TestExplainLooksUpAToolsConnectionName(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "support")
	connection, err := inTx(t, txDB, func(ctx context.Context) (*configuration.McpConnection, error) {
		created, err := r.Mutation().CreateBoundary(ctx, model.NewBoundary{
			Name: "no-github",
			Rules: graphql.OmittableOf([]*model.BoundaryRuleInput{{
				Name:   "no-github-tools",
				Action: model.BoundaryActionToolCall,
				When:   strOf(`tool.source.kind == "mcp" && tool.source.name == "github"`),
				Effect: model.BoundaryEffectDeny,
			}}),
		})
		if err != nil {
			return nil, err
		}
		if _, err := r.Mutation().UpdateMesh(ctx, meshID, model.UpdateMesh{
			Boundaries: graphql.OmittableOf([]*model.NewBoundaryMeshAssociation{{BoundaryID: created.ID}}),
		}); err != nil {
			return nil, err
		}
		return r.mcpConnectionQueries.CreateMcpConnection(ctx, &configuration.McpConnectionCreateParams{
			Name:      "github",
			Transport: httpTransport(configuration.McpConnectionAuthenticationTypeNone),
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	explain := func(tool *model.BoundaryToolInput) (*model.BoundaryDecision, error) {
		return inTx(t, txDB, func(ctx context.Context) (*model.BoundaryDecision, error) {
			return r.Query().ExplainBoundaryDecision(ctx, model.BoundaryExplainInput{
				Action: model.BoundaryActionToolCall,
				MeshID: graphql.OmittableOf(&meshID),
				Draft:  graphql.OmittableOf(new(true)),
				Tool:   graphql.OmittableOf(tool),
			})
		})
	}
	connectionID := connection.ID.ExternalRepresentation()
	d, err := explain(&model.BoundaryToolInput{
		Name:       strOf("create_issue"),
		SourceKind: model.BoundaryToolSourceKindMcp,
		SourceID:   graphql.OmittableOf(&connectionID),
	})
	if err != nil || d.Outcome != model.BoundaryDecisionOutcomeDeny || d.Rule == nil || *d.Rule != "no-github-tools" {
		t.Errorf("got %+v, %v; want deny by no-github-tools", d, err)
	}
	if _, err := explain(&model.BoundaryToolInput{SourceKind: model.BoundaryToolSourceKindMcp, Name: strOf("create_issue")}); err == nil || !strings.Contains(err.Error(), "sourceID") {
		t.Errorf("err = %v, want one asking for sourceID", err)
	}
}

func TestBoundaryDecisionLooksUpARecordedDecision(t *testing.T) {
	txDB := setupTraceDB(t)
	r := &Resolver{boundaryDecisionQueries: conversation.NewBoundaryDecisionQueries(txDB)}
	boundaryID := configuration.BoundaryID(7)
	decision := &boundary.Decision{
		ID:         "rbpd_test",
		Action:     boundary.ConversationCreate,
		Outcome:    boundary.Denied,
		Reason:     boundary.ReasonError,
		Boundary:   "internal-only",
		Rule:       "internal",
		Boundaries: []boundary.BoundaryRef{{ID: boundaryID.ExternalRepresentation(), Name: "internal-only"}},
		Rules: []boundary.RuleTrace{
			{Boundary: "internal-only", Name: "internal", Effect: boundary.Deny, When: "error: no such key: team"},
			{Boundary: "internal-only", Name: "audit", Effect: boundary.Deny, When: true, ReportOnly: true},
		},
	}
	if err := convruntime.NewBoundaryDecisionStore(txDB).RecordDecision(context.Background(), decision); err != nil {
		t.Fatal(err)
	}

	lookUp := func(decisionID string) *model.BoundaryDecision {
		t.Helper()
		found, err := inTx(t, txDB, func(ctx context.Context) (*model.BoundaryDecision, error) {
			return r.Query().BoundaryDecision(ctx, decisionID)
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	found := lookUp("rbpd_test")
	if found.Outcome != model.BoundaryDecisionOutcomeDeny || found.Reason == nil || *found.Reason != model.BoundaryDecisionReasonError {
		t.Errorf("recorded decision = %+v, want deny with reason ERROR", found)
	}
	if len(found.Boundaries) != 1 || found.Boundaries[0].ID != boundaryID {
		t.Errorf("boundaries = %+v, want the one checked", found.Boundaries)
	}
	if len(found.Rules) != 2 {
		t.Fatalf("rules = %+v, want two", found.Rules)
	}
	if failed := found.Rules[0]; failed.Applies || failed.Error == nil || *failed.Error != "no such key: team" {
		t.Errorf("failed rule = %+v, want its error", failed)
	}
	if audit := found.Rules[1]; !audit.Applies || audit.Error != nil || !audit.ReportOnly {
		t.Errorf("report-only rule = %+v, want it to apply", audit)
	}
	if found := lookUp("rbpd_missing"); found != nil {
		t.Errorf("missing decision = %v, want null", found)
	}
}

// A boundary that reads something that can be missing without checking first
// is saved, and warns of it.
func TestABoundaryWarnsOfUncheckedReads(t *testing.T) {
	r, txDB := configTestResolver(t)
	input := supportOnly("beta-only")
	input.Rules.Value()[0].When = strOf(`route.name != "beta"`)
	created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().CreateBoundary(ctx, input)
	})
	if err != nil {
		t.Fatal(err)
	}
	warnings, err := inTx(t, txDB, func(ctx context.Context) ([]string, error) {
		return r.Boundary().Warnings(ctx, created)
	})
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "route is null") {
		t.Errorf("warnings = %q, %v; want one about route", warnings, err)
	}
}

// A boundary's warnings come from the boundary as it was compiled when last
// saved, so reading them again compiles nothing.
func TestABoundaryIsCompiledOnceEachTimeItIsSaved(t *testing.T) {
	r, txDB := configTestResolver(t)
	created, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().CreateBoundary(ctx, supportOnly("support"))
	})
	if err != nil {
		t.Fatal(err)
	}
	compile := func(stored *configuration.Boundary) *boundary.Boundary {
		t.Helper()
		compiled, err := inTx(t, txDB, func(ctx context.Context) (*boundary.Boundary, error) {
			if _, err := r.Boundary().Warnings(ctx, stored); err != nil {
				return nil, err
			}
			return r.boundarySource.Compile(ctx, stored)
		})
		if err != nil {
			t.Fatal(err)
		}
		return compiled
	}
	first := compile(created)
	if again := compile(created); again != first {
		t.Error("reading the boundary again compiled it again")
	}

	updated, err := inTx(t, txDB, func(ctx context.Context) (*configuration.Boundary, error) {
		return r.Mutation().UpdateBoundary(ctx, created.ID, model.UpdateBoundary{Description: strOf("changed")})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Skip("the update kept the same time; nothing to compare")
	}
	if compile(updated) == first {
		t.Error("the saved change was not compiled")
	}
}
