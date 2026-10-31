package mesh

import (
	"context"
	"fmt"
	"time"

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

// ErrVersionNotFound is a mesh version that does not exist.
var ErrVersionNotFound = errors.New("mesh version not found")

type Mesh struct {
	inputLinks    map[string]*link
	links         map[LinkID]*link
	nodes         map[NodeID]Node
	modelSet      model.Set
	toolExecutor  externaltool.ToolExecutor
	checkpointer  Checkpointer
	dispatcher    Dispatcher
	eventHooks    []eventhooks.EventHook
	maxIterations int

	maxToolFailures        int
	maxToolFailuresPerTool int
}

// Request starts a request: it records the request and its first checkpoints,
// and schedules the first step. It runs in the caller's write transaction.
//
// A hook can refuse the request as it starts. Request then returns the hook's
// error, and the caller's transaction must roll back, since the request was
// already added.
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
	if err := eventhooks.OnRequestStarting(ctx); err != nil {
		return "", err
	}
	err = convo.UpdateRequest(ctx, requestID, func(ctx context.Context, req conversation.Request) error {
		n := &nodeContext{mesh: m, convo: convo, reqID: req.ID(), req: req}
		root, err := n.addCheckpoint(ctx, &checkpoint.New{
			NodeID: string(outputNodeID),
			Actions: []*checkpoint.Action{
				{
					ActionID:   startActionID,
					ActionType: checkpoint.ActionTypeExecuteAgent,
					Target:     serializable.VString(il.id),
					Input:      value,
				},
			},
		})
		if err != nil {
			return err
		}
		trace.AddRequest(ctx, convo.ID(), requestID, root, value)
		return m.enterLink(ctx, n, root, startActionID, il, value, nil)
	})
	if err != nil {
		return "", err
	}
	return requestID, nil
}

const startActionID = "start"

// Resume resumes a suspended tool call, such as one that started a task or
// one whose reply comes later, with the response it waited for: it records
// the response, and schedules the call to go on with it. It runs in the
// caller's write transaction, and returns checkpoint.ErrNotDue when the call
// isn't waiting, already has a result, or its request has ended.
func (m *Mesh) Resume(ctx context.Context, convo conversation.Conversation, token checkpoint.ResumeToken, response externaltool.ResumeResponse) error {
	if token.IsStep() {
		return errors.Enhanced(
			fmt.Errorf("resume token %s is not a tool call", token.Checkpoint()),
		).WithUserMessage("Invalid resume token").WithCategory(errors.ErrorCategoryValidation)
	}
	ctx = trace.ForConversation(ctx, convo)
	st, err := m.checkpointer.Load(ctx, convo, token.Checkpoint())
	if err != nil {
		return err
	}
	if !st.ResultDue(token.Action()) {
		return checkpoint.ErrNotDue
	}
	err = convo.UpdateRequest(ctx, st.RequestID, func(ctx context.Context, req conversation.Request) error {
		if err := m.checkpointer.AddResumeResponse(ctx, convo, st.ID, token.Action(), response); err != nil {
			return err
		}
		n := &nodeContext{mesh: m, convo: convo, reqID: req.ID(), req: req}
		return n.dispatch(ctx, token, time.Time{})
	})
	if errors.Is(err, conversation.ErrRequestNotActive) {
		// The request ended while the call waited: there is nothing to resume.
		return fmt.Errorf("%w: %w", checkpoint.ErrNotDue, err)
	}
	return err
}

// join records an action's result, and resumes the node when no action of the
// checkpoint is outstanding any more.
func (m *Mesh) join(ctx context.Context, n *nodeContext, cp checkpoint.ID, result *checkpoint.Result) error {
	if err := m.checkpointer.AddResult(ctx, n.convo, cp, result); err != nil {
		return err
	}
	st, err := m.checkpointer.Load(ctx, n.convo, cp)
	if err != nil {
		return err
	}
	if st.Outstanding() > 0 {
		return nil
	}
	node, err := m.node(st.NodeID)
	if err != nil {
		return err
	}
	return node.resume(trace.SetCheckpoint(ctx, cp), n, st)
}

// enterLink enters the node a link leads to, from an action of checkpoint from.
// A link that transfers control passes on the response links it was given;
// any other link is answered back to the action.
func (m *Mesh) enterLink(ctx context.Context, n *nodeContext, from checkpoint.ID, actionID string, l *link, message serializable.Value, inherited []*checkpoint.ResponseLink) error {
	var responseLinks []*checkpoint.ResponseLink
	if l.transfersControl {
		responseLinks = inherited
	} else {
		responseLinks = make([]*checkpoint.ResponseLink, 0, len(l.responses))
		for _, response := range l.responses {
			responseLinks = append(responseLinks, &checkpoint.ResponseLink{
				LinkID:                string(l.id),
				ResponseName:          response.Name,
				CompletedCheckpointID: from,
				CompletedActionID:     actionID,
			})
		}
	}

	if l.messageType != nil {
		vv, err := l.messageType.Validate(message)
		if err != nil {
			return fmt.Errorf("invalid message: %w", err)
		}
		message = vv
	}

	ctx = trace.AddHop(ctx, from, n.requestID(), string(l.id), actionID)
	_, err := l.node.enter(ctx, n, message, responseLinks)
	return err
}

func (m *Mesh) node(id string) (Node, error) {
	node, ok := m.nodes[NodeID(id)]
	if !ok {
		return nil, fmt.Errorf("node not found: %s", id)
	}
	return node, nil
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
// followed by whatever content came with it. Every asset the output holds is
// linked to the conversation.
func toolResponseToValues(ctx context.Context, convo conversation.Conversation, response *externaltool.CallResponse) ([]serializable.Value, error) {
	values := make([]serializable.Value, 0, len(response.Output))
	for _, item := range response.Output {
		if returned, ok := item.(*resource.Returned); ok {
			if id, ok := resource.AssetOf(&returned.Resource); ok {
				if err := convo.LinkAsset(ctx, id); err != nil {
					return nil, fmt.Errorf("failed to link asset: %w", err)
				}
			}
			if err := linkReferencedAssets(ctx, convo, returned.Content); err != nil {
				return nil, err
			}
			added, err := convo.AddResource(ctx, &returned.Resource)
			if err != nil {
				return nil, fmt.Errorf("failed to add resource: %w", err)
			}
			values = append(values, resource.Reference(added.Handle))
			if returned.Content != nil {
				values = append(values, returned.Content)
			}
		} else if data, ok := item.(serializable.Value); ok {
			if err := linkReferencedAssets(ctx, convo, data); err != nil {
				return nil, err
			}
			values = append(values, data)
		} else {
			return nil, fmt.Errorf("unexpected output type: %T", item)
		}
	}
	return values, nil
}

// linkReferencedAssets links every asset a value refers to, such as the bytes
// of a resource a tool embedded or a read returned.
func linkReferencedAssets(ctx context.Context, convo conversation.Conversation, value serializable.Value) error {
	switch t := value.(type) {
	case serializable.VReference:
		if t.Type() == resource.AssetReferenceType {
			if err := convo.LinkAsset(ctx, t.ID()); err != nil {
				return fmt.Errorf("failed to link asset: %w", err)
			}
		}
	case serializable.VMap:
		for _, item := range t.Items() {
			if err := linkReferencedAssets(ctx, convo, item); err != nil {
				return err
			}
		}
	case serializable.VList:
		var err error
		for _, item := range t.Items(&err) {
			if err := linkReferencedAssets(ctx, convo, item); err != nil {
				return err
			}
		}
		return err
	}
	return nil
}
