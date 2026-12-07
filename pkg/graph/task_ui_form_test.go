package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func taskTestResolver(t *testing.T) *Resolver {
	t.Helper()
	r, txDB := subscriptionResolver(t)
	r.taskDefinitionQueries = configuration.NewTaskDefinitionQueries(txDB)
	r.taskDefinitionUIFormQueries = configuration.NewTaskDefinitionUIFormQueries(txDB)
	return r
}

var (
	confirmTaskInput = &serializable.TMap{Properties: serializable.TProperties{
		{Name: "question", Type: &serializable.TString{}, Required: true},
	}}
	confirmTaskOutput = &serializable.TMap{Properties: serializable.TProperties{
		{Name: "confirmed", Type: &serializable.TBool{}, Required: true},
	}}
)

const confirmTaskForm = `{"open": {"components": [
  {"id": "root", "component": "Column", "children": ["question", "yes", "no"]},
  {"id": "question", "component": "Text", "text": {"path": "/question"}},
  {"id": "yes", "component": "Button", "child": "yes_label", "action": {"event": {"name": "yes", "context": {"confirmed": true}}}},
  {"id": "yes_label", "component": "Text", "text": "Yes"},
  {"id": "no", "component": "Button", "child": "no_label", "action": {"event": {"name": "no", "context": {"confirmed": false}}}},
  {"id": "no_label", "component": "Text", "text": "No"}
]}}`

func taskUIFormsOf(ctx context.Context, t *testing.T, r *Resolver, td *configuration.TaskDefinition) map[model.ClientTaskUIFormType]string {
	t.Helper()
	forms, err := r.ClientTaskDefinition().UIForms(ctx, td)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[model.ClientTaskUIFormType]string, len(forms))
	for _, f := range forms {
		typ, err := r.ClientTaskUIForm().Type(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		out[typ] = f.Definition
	}
	return out
}

func TestTaskUIFormLifecycle(t *testing.T) {
	r := taskTestResolver(t)
	m := r.Mutation()

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	created, err := m.CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "confirm",
		Description:       "Ask the user to confirm.",
		InputMessageType:  confirmTaskInput,
		OutputMessageType: confirmTaskOutput,
		UIForms:           graphql.OmittableOf([]*model.ClientTaskUIFormInput{{Type: model.ClientTaskUIFormTypeA2ui, Definition: confirmTaskForm}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if forms := taskUIFormsOf(ctx, t, r, created); forms[model.ClientTaskUIFormTypeA2ui] != confirmTaskForm || len(forms) != 1 {
		t.Fatalf("forms of the created task = %v", forms)
	}

	// Changing the description keeps the forms.
	updated, err := m.UpdateClientTaskDefinition(ctx, created.ID, model.UpdateClientTaskDefinition{
		Description: graphql.OmittableOf(new("Confirm an action.")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if forms := taskUIFormsOf(ctx, t, r, updated); len(forms) != 1 {
		t.Errorf("an update without forms changed them: %v", forms)
	}

	// An output schema the form no longer matches is refused.
	_, err = m.UpdateClientTaskDefinition(ctx, created.ID, model.UpdateClientTaskDefinition{
		OutputMessageType: graphql.OmittableOf(&serializable.TMap{Properties: serializable.TProperties{
			{Name: "approved", Type: &serializable.TBool{}, Required: true},
		}}),
	})
	if err == nil || !strings.Contains(err.Error(), `context has no "approved"`) {
		t.Errorf("error = %v, want one about the form's context", err)
	}

	// An empty list removes the forms.
	updated, err = m.UpdateClientTaskDefinition(ctx, created.ID, model.UpdateClientTaskDefinition{
		UIForms: graphql.OmittableOf([]*model.ClientTaskUIFormInput{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if forms := taskUIFormsOf(ctx, t, r, updated); len(forms) != 0 {
		t.Errorf("forms after removing them = %v", forms)
	}
}

func TestTaskSlackFormLifecycle(t *testing.T) {
	r := taskTestResolver(t)

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	created, err := r.Mutation().CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "confirm",
		Description:       "Ask the user to confirm.",
		InputMessageType:  confirmTaskInput,
		OutputMessageType: confirmTaskOutput,
		UIForms: graphql.OmittableOf([]*model.ClientTaskUIFormInput{
			{Type: model.ClientTaskUIFormTypeA2ui, Definition: confirmTaskForm},
			{Type: model.ClientTaskUIFormTypeSLACkBlockKit, Definition: confirmTaskSlackForm},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	forms := taskUIFormsOf(ctx, t, r, created)
	if len(forms) != 2 || forms[model.ClientTaskUIFormTypeA2ui] != confirmTaskForm || forms[model.ClientTaskUIFormTypeSLACkBlockKit] != confirmTaskSlackForm {
		t.Errorf("forms of the created task = %v", forms)
	}
}

func TestCreateTaskDefinitionRefusesAnInvalidForm(t *testing.T) {
	r := taskTestResolver(t)
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	_, err = r.Mutation().CreateClientTaskDefinition(ctx, model.NewClientTaskDefinition{
		Name:              "confirm",
		Description:       "Ask the user to confirm.",
		InputMessageType:  confirmTaskInput,
		OutputMessageType: confirmTaskOutput,
		UIForms:           graphql.OmittableOf([]*model.ClientTaskUIFormInput{{Type: model.ClientTaskUIFormTypeA2ui, Definition: `{"open": {"components": [{"id": "root", "component": "Text", "text": "hi"}]}}`}}),
	})
	if err == nil || !strings.Contains(err.Error(), "nothing can complete the task") {
		t.Fatalf("error = %v, want one about the form", err)
	}
	if _, err := r.taskDefinitionQueries.GetTaskDefinitionByName(ctx, "confirm"); err == nil {
		t.Error("the task definition was created anyway")
	}
}
