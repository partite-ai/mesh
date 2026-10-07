package mesh

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type Mesh struct {
	inputLinks map[string]*link
	links      map[LinkID]*link
	modelSet   model.Set
	executor   *ActionExecutor
	eventHooks []eventhooks.EventHook
}

func (m *Mesh) Request(ctx context.Context, convo conversation.Conversation, inputName string, value serializable.VMap, opts ...conversation.RequestOption) (conversation.RequestID, error) {
	ctx = trace.ForConversation(ctx, convo)
	il, ok := m.inputLinks[inputName]
	if !ok {
		return "", errors.Enhanced(
			fmt.Errorf("input not found: %s", inputName),
		).WithUserMessage(
			fmt.Sprintf("Input not found: %q", inputName),
		).WithCategory(errors.ErrorCategoryNotFound)
	}

	if il.messageType != nil {
		_, err := il.messageType.Validate(value)
		if err != nil {
			return "", errors.Enhanced(
				fmt.Errorf("invalid input for %s: %w", inputName, err),
			).WithUserMessage(
				fmt.Sprintf("Schema validation failed for input %q: %s", inputName, err.Error()),
			).WithCategory(errors.ErrorCategoryValidation)
		}
	}

	requestID, err := convo.AddRequest(ctx, inputName, value, opts...)
	if err != nil {
		return "", err
	}

	ctx = eventhooks.WithHooks(ctx, convo, requestID, m.eventHooks...)

	cp, err := convo.CreateCheckpoint(
		ctx,
		string(outputNodeID),
		serializable.VString(requestID),
		nil,
		[]*checkpoint.Action{
			{
				ActionID:   "start",
				ActionType: checkpoint.ActionTypeExecuteAgent,
				Status:     checkpoint.ActionStatusPending,
				Target:     serializable.VString(il.id),
				Input:      value,
			},
		},
	)

	if err != nil {
		return "", err
	}

	trace.AddRequest(ctx, convo.ID(), requestID, cp.ID(), value)
	err = m.executor.dispatcher.DispatchTraverseLinkAction(ctx, convo, requestID, cp.ID(), "start", il.id, value)

	return requestID, err
}

func (m *Mesh) Resume(ctx context.Context, convo conversation.Conversation, resumeToken serializable.Value, toolResponse *externaltool.CallResponse) error {
	var requestID conversation.RequestID
	var checkpointID checkpoint.ID
	var actionID string
	if m, ok := resumeToken.(serializable.VMap); ok {
		if requestIDVal, ok := m.Get("requestID"); ok {
			if s, ok := requestIDVal.(serializable.VString); ok {
				requestID = conversation.RequestID(s)
			} else {
				return errors.Enhanced(
					fmt.Errorf("invalid requestID in resume token"),
				).WithUserMessage(
					"Invalid resume token",
				).WithCategory(errors.ErrorCategoryValidation)
			}
		} else {
			return errors.Enhanced(
				fmt.Errorf("missing requestID in resume token"),
			).WithUserMessage(
				"Invalid resume token",
			).WithCategory(errors.ErrorCategoryValidation)
		}

		if checkpointIDVal, ok := m.Get("checkpointID"); ok {
			if s, ok := checkpointIDVal.(serializable.VString); ok {
				checkpointID = checkpoint.ID(s)
			} else {
				return errors.Enhanced(
					fmt.Errorf("invalid checkpointID in resume token"),
				).WithUserMessage(
					"Invalid resume token",
				).WithCategory(errors.ErrorCategoryValidation)
			}
		} else {
			return errors.Enhanced(
				fmt.Errorf("missing checkpointID in resume token"),
			).WithUserMessage(
				"Invalid resume token",
			).WithCategory(errors.ErrorCategoryValidation)
		}

		if responseLinkIDVal, ok := m.Get("actionID"); ok {
			if s, ok := responseLinkIDVal.(serializable.VString); ok {
				actionID = string(s)
			} else {
				return errors.Enhanced(
					fmt.Errorf("invalid actionID in resume token"),
				).WithUserMessage(
					"Invalid resume token",
				).WithCategory(errors.ErrorCategoryValidation)
			}
		} else {
			return errors.Enhanced(
				fmt.Errorf("missing actionID in resume token"),
			).WithUserMessage(
				"Invalid resume token",
			).WithCategory(errors.ErrorCategoryValidation)
		}
	} else {
		return errors.Enhanced(
			fmt.Errorf("invalid resume token"),
		).WithUserMessage(
			"Invalid resume token",
		).WithCategory(errors.ErrorCategoryValidation)
	}

	values, err := toolResponseToValues(ctx, convo, toolResponse)
	if err != nil {
		return fmt.Errorf("failed to convert tool response to content blocks: %w", err)
	}

	ctx = eventhooks.WithHooks(ctx, convo, requestID, m.eventHooks...)

	return m.executor.dispatcher.DispatchCompleteAction(ctx, convo, requestID, checkpointID, actionID, values, toolResponse.IsError)
}

func (m *Mesh) ActionExecutor() *ActionExecutor {
	return m.executor
}

func (m *Mesh) Intents() []*IntentDescription {
	var intentDescriptions []*IntentDescription
	for name, link := range m.inputLinks {
		var responses []*ResponseDescription
		for _, resp := range link.responses {
			responses = append(responses, resp)
		}
		intentDescriptions = append(intentDescriptions, &IntentDescription{
			Name:             name,
			Description:      link.description,
			InputMessageType: link.messageType,
			Responses:        responses,
		})
	}
	return intentDescriptions
}

type IntentDescription struct {
	Name             string
	Description      string
	InputMessageType *serializable.TMap
	Responses        []*ResponseDescription
}

// toolResponseToValues turns a tool's output into the values of its result. A
// resource it returned enters the conversation and appears by its handle,
// followed by whatever content came with it.
func toolResponseToValues(ctx context.Context, convo conversation.Conversation, response *externaltool.CallResponse) ([]serializable.Value, error) {
	values := make([]serializable.Value, 0, len(response.Output))
	for _, item := range response.Output {
		if returned, ok := item.(*resource.Returned); ok {
			added, err := convo.AddResource(ctx, &returned.Resource)
			if err != nil {
				return nil, fmt.Errorf("failed to add resource: %w", err)
			}
			values = append(values, resource.Reference(added.Handle))
			if returned.Content != nil {
				values = append(values, returned.Content)
			}
		} else if data, ok := item.(serializable.Value); ok {
			values = append(values, data)
		} else {
			return nil, fmt.Errorf("unexpected output type: %T", item)
		}
	}
	return values, nil
}
