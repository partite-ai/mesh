package graph

import (
	"context"
	"strings"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// taskUIFormsFromInput returns the UI forms given in a task definition's input.
func taskUIFormsFromInput(in []*model.ClientTaskUIFormInput) []task.UIForm {
	forms := make([]task.UIForm, 0, len(in))
	for _, f := range in {
		if f == nil {
			continue
		}
		forms = append(forms, task.UIForm{
			Type:       task.UIFormType(strings.ToLower(string(f.Type))),
			Definition: f.Definition,
		})
	}
	return forms
}

// taskUIFormsFromConfig returns stored UI forms as runtime forms.
func taskUIFormsFromConfig(stored []*configuration.TaskDefinitionUIForm) []task.UIForm {
	forms := make([]task.UIForm, 0, len(stored))
	for _, f := range stored {
		forms = append(forms, task.UIForm{Type: task.UIFormType(f.Type), Definition: f.Definition})
	}
	return forms
}

// checkTaskUIForms checks a task definition's UI forms against its input and
// output types. A problem is the caller's to fix.
func checkTaskUIForms(forms []task.UIForm, input *serializable.TMap, output *serializable.TMap) error {
	if err := task.ValidateUIForms(forms, input, output); err != nil {
		return perrors.Enhanced(err).WithCategory(perrors.ErrorCategoryValidation).WithUserMessage(err.Error())
	}
	return nil
}

// taskUIFormsAfterUpdate returns the UI forms a task definition has after an
// update: the ones given, or else the stored ones.
func (r *Resolver) taskUIFormsAfterUpdate(ctx context.Context, taskDefinitionID configuration.TaskDefinitionID, given graphql.Omittable[[]*model.ClientTaskUIFormInput]) ([]task.UIForm, error) {
	if given.IsSet() {
		return taskUIFormsFromInput(given.Value()), nil
	}
	stored, err := r.taskDefinitionUIFormQueries.FindTaskDefinitionUIFormsForTaskDefinition(ctx, taskDefinitionID)
	if err != nil {
		return nil, err
	}
	return taskUIFormsFromConfig(stored), nil
}

// replaceTaskUIForms replaces all UI forms of a task definition.
func (r *Resolver) replaceTaskUIForms(ctx context.Context, taskDefinitionID configuration.TaskDefinitionID, forms []task.UIForm) error {
	if err := r.taskDefinitionUIFormQueries.DeleteTaskDefinitionUIFormsForTaskDefinition(ctx, taskDefinitionID); err != nil {
		return err
	}
	for _, f := range forms {
		if _, err := r.taskDefinitionUIFormQueries.CreateTaskDefinitionUIForm(ctx, &configuration.TaskDefinitionUIFormCreateParams{
			TaskDefinitionID: taskDefinitionID,
			Type:             string(f.Type),
			Definition:       f.Definition,
		}); err != nil {
			return err
		}
	}
	return nil
}
