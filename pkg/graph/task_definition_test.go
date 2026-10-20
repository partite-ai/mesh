package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	runtimemodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func taskDefinitionTestResolver(t *testing.T) *Resolver {
	t.Helper()
	r, txDB := subscriptionResolver(t)
	r.taskDefinitionQueries = configuration.NewTaskDefinitionQueries(txDB)
	r.taskDefinitionUIFormQueries = configuration.NewTaskDefinitionUIFormQueries(txDB)
	return r
}

// objectSchema is an object schema with one required string property.
func objectSchema(t *testing.T, property, description string) *serializable.TMap {
	t.Helper()
	typ, err := serializable.TypeFromJsonSchemaMap(map[string]any{
		"type": "object",
		"properties": map[string]any{
			property: map[string]any{"type": "string", "description": description},
		},
		"required": []any{property},
	})
	if err != nil {
		t.Fatal(err)
	}
	return typ.(*serializable.TMap)
}

func propertyNames(m *serializable.TMap) []string {
	return m.Properties.Names()
}

func TestCreateTaskDefinitionOverwriteExisting(t *testing.T) {
	r := taskDefinitionTestResolver(t)
	m := r.Mutation()

	// The whole test runs in one transaction, as a request does. A statement
	// sqlite refuses fails alone and leaves the transaction open.
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	overwrite := true
	created, err := m.CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "approve_plan",
		Description:       "Approve a plan.",
		InputMessageType:  objectSchema(t, "plan", "The plan"),
		OutputMessageType: objectSchema(t, "approved", "Whether it is approved"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Without the flag a second definition of the name is still refused.
	if _, err := m.CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "approve_plan",
		Description:       "Again.",
		InputMessageType:  objectSchema(t, "plan", "The plan"),
		OutputMessageType: objectSchema(t, "approved", "Whether it is approved"),
	}); err == nil {
		t.Fatal("a second task definition named approve_plan was created")
	}

	// With it, the existing definition takes the new description and schemas
	// and keeps its ID.
	overwritten, err := m.CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "approve_plan",
		Description:       "Approve or reject a plan.",
		InputMessageType:  objectSchema(t, "proposal", "The proposal"),
		OutputMessageType: objectSchema(t, "verdict", "The verdict"),
		OverwriteExisting: graphql.OmittableOf(&overwrite),
	})
	if err != nil {
		t.Fatal(err)
	}
	if overwritten.ID != created.ID {
		t.Errorf("overwrite gave ID %v, want the existing %v", overwritten.ID, created.ID)
	}
	if overwritten.Name != "approve_plan" || overwritten.Description != "Approve or reject a plan." {
		t.Errorf("overwritten = %+v", overwritten)
	}
	if got := propertyNames(overwritten.InputMessageType); len(got) != 1 || got[0] != "proposal" {
		t.Errorf("input properties = %v, want [proposal]", got)
	}
	if got := propertyNames(overwritten.OutputMessageType); len(got) != 1 || got[0] != "verdict" {
		t.Errorf("output properties = %v, want [verdict]", got)
	}

	// A name nothing has yet is created as usual.
	fresh, err := m.CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "rate_answer",
		Description:       "Rate an answer.",
		InputMessageType:  objectSchema(t, "answer", "The answer"),
		OutputMessageType: objectSchema(t, "rating", "The rating"),
		OverwriteExisting: graphql.OmittableOf(&overwrite),
	})
	if err != nil {
		t.Fatal(err)
	}
	if fresh.ID == created.ID || fresh.Name != "rate_answer" {
		t.Errorf("fresh = %+v", fresh)
	}

	// A seeded definition is overwritten like any other, which is what lets
	// an exported configuration apply to a database that seeded its own.
	seeded, err := r.taskDefinitionQueries.GetTaskDefinitionByName(ctx, "ask_question")
	if err != nil {
		t.Fatal(err)
	}
	replaced, err := m.CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "ask_question",
		Description:       "Ask our way.",
		InputMessageType:  objectSchema(t, "question", "The question"),
		OutputMessageType: objectSchema(t, "answer", "The answer"),
		OverwriteExisting: graphql.OmittableOf(&overwrite),
	})
	if err != nil {
		t.Fatal(err)
	}
	if replaced.ID != seeded.ID || replaced.Description != "Ask our way." {
		t.Errorf("replaced = %+v, want the seeded ID %v with the new description", replaced, seeded.ID)
	}
}

// A copy of an agent keeps its tasks.
func TestCopyAgentCopiesTasks(t *testing.T) {
	r, txDB := subscriptionResolver(t)
	r.taskDefinitionQueries = configuration.NewTaskDefinitionQueries(txDB)
	r.taskDefinitionUIFormQueries = configuration.NewTaskDefinitionUIFormQueries(txDB)
	r.taskAgentAssociationQueries = configuration.NewTaskAgentAssociationQueries(txDB)
	r.agentQueries = configuration.NewAgentQueries(txDB)
	r.agentVersionQueries = configuration.NewAgentVersionQueries(txDB)
	r.mcpConnectionAgentAssociationQueries = configuration.NewMcpConnectionAgentAssociationQueries(txDB)
	r.particleAgentAssociationQueries = configuration.NewParticleAgentAssociationQueries(txDB)
	r.skillAgentAssociationQueries = configuration.NewSkillAgentAssociationQueries(txDB)
	r.memoryInteractionProfileAgentAssociationQueries = configuration.NewMemoryInteractionProfileAgentAssociationQueries(txDB)
	m := r.Mutation()

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	approve, err := m.CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "approve_plan",
		Description:       "Approve a plan.",
		InputMessageType:  objectSchema(t, "plan", "The plan"),
		OutputMessageType: objectSchema(t, "approved", "Whether it is approved"),
	})
	if err != nil {
		t.Fatal(err)
	}
	askQuestion, err := r.taskDefinitionQueries.GetTaskDefinitionByName(ctx, "ask_question")
	if err != nil {
		t.Fatal(err)
	}

	source, err := m.CreateAgent(ctx, model.NewAgent{
		Name:             "planner",
		TaskInstructions: "Plan things.",
		ModelComplexity:  runtimemodel.ComplexityMedium,
		InputMessageType: &serializable.TMap{},
		ClientTasks: graphql.OmittableOf([]*model.NewClientTaskAgentAssociation{
			{ClientTaskDefinitionID: approve.ID},
			{ClientTaskDefinitionID: askQuestion.ID},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	copied, err := m.CopyAgent(ctx, source.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if copied == nil || copied.AgentID == source.AgentID {
		t.Fatalf("copied = %+v", copied)
	}

	assocs, err := r.taskAgentAssociationQueries.FindTaskAgentAssociationsForAgentVersion(ctx, copied.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[configuration.TaskDefinitionID]bool{}
	for _, a := range assocs {
		got[a.TaskDefinitionID] = true
	}
	if len(assocs) != 2 || !got[approve.ID] || !got[askQuestion.ID] {
		t.Errorf("copy's tasks = %v, want approve_plan and ask_question once each", assocs)
	}
}

// The seeded descriptions point the model from ask_question to pick_one and
// multi_select when the answer is one of a set of options.
func TestSeededTaskDescriptions(t *testing.T) {
	r := taskDefinitionTestResolver(t)
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	for name, want := range map[string]string{
		"ask_question": "use pick_one or multi_select instead",
		"pick_one":     "Prefer this over ask_question",
		"multi_select": "Prefer this over ask_question",
	} {
		td, err := r.taskDefinitionQueries.GetTaskDefinitionByName(ctx, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(td.Description, want) {
			t.Errorf("%s description = %q, want it to contain %q", name, td.Description, want)
		}
	}
}
