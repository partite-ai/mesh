package mesh

import (
	"context"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/agent"
	"github.com/partite-ai/mesh/pkg/runtime/artifact"
	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/grounding"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

type AgentNodeHandler interface {
	HandleRequest(ctx context.Context, request *agent.Request) (*agent.Response, error)
}

type AgentToolProvider interface {
	GetAgentToolDefinitions(ctx context.Context, conversation conversation.Conversation) ([]*externaltool.Definition, error)
}

type MultiToolProvider []AgentToolProvider

func (mtp MultiToolProvider) GetAgentToolDefinitions(ctx context.Context, conversation conversation.Conversation) ([]*externaltool.Definition, error) {
	var tools []*externaltool.Definition
	for _, provider := range mtp {
		providerTools, err := provider.GetAgentToolDefinitions(ctx, conversation)
		if err != nil {
			return nil, err
		}
		tools = append(tools, providerTools...)
	}
	return tools, nil
}

type agentNode struct {
	id                         NodeID
	mesh                       *Mesh
	agent                      AgentNodeHandler
	toolProvider               AgentToolProvider
	links                      []*link
	sendThinkingToUser         bool
	sendMessagesToUser         bool
	includeConversationHistory bool
}

var _ Node = &agentNode{}

func (n *agentNode) nodeID() NodeID {
	return n.id
}

func (n *agentNode) enter(ctx context.Context, convo conversation.Conversation, request conversation.Request, responseLinks []*checkpoint.ResponseLink, input serializable.Value) (serializable.Value, []nodeAction, error) {
	log.Debug(ctx, "entering agent node", "id", n.id)
	var convoState []model.MessagePart
	if n.includeConversationHistory {
		histData, err := convo.GetAttachment(ctx, fmt.Sprintf("conversation_history_%s", n.id))
		if err != nil {
			log.Error(ctx, "failed to get conversation history", "error", err)
			return nil, nil, fmt.Errorf("failed to get conversation history: %w", err)
		}
		if histData != nil {
			history, err := restoreMessageParts(histData)
			if err != nil {
				log.Error(ctx, "failed to restore message parts", "error", err)
				return nil, nil, fmt.Errorf("failed to restore message parts: %w", err)
			}
			convoState = append(convoState, history...)

			// A bit tricky: the conversation history will end with a tool call that
			// transmits the output to the user. We need to add a response to that tool
			// call to the model sees a sensible history.
			unfinishedCalls := make(map[string]struct{})
			var completeCallsEnc completeToolCallsEncoder
			completeCallsEnc.uncompletedCalls = unfinishedCalls
			for _, part := range history {
				switch part := part.(type) {
				case model.ModelResponsePartToolUse:
					unfinishedCalls[part.GetToolCallID()] = struct{}{}
				default:
					part.EncodeMessagePart(&completeCallsEnc)
				}
			}

			for callID := range unfinishedCalls {
				convoState = append(convoState, model.NewToolOutputPart(callID, []serializable.Value{
					serializable.VString("<status>ok</status>"),
				}, false))
			}
		}
		convoState = append(convoState, model.NewUserMessagePart(input))
	} else {
		convoState = []model.MessagePart{
			model.NewUserMessagePart(input),
		}
	}
	return n.callAgent(ctx, request, convo, convoState, responseLinks)
}
func (n *agentNode) resume(ctx context.Context, conversation conversation.Conversation, request conversation.Request, responseLinks []*checkpoint.ResponseLink, state serializable.Value, results []nodeActionResult) (serializable.Value, []nodeAction, error) {
	log.Debug(ctx, "resuming agent node", "id", n.id)
	m, ok := state.(serializable.VMap)
	if !ok {
		return nil, nil, fmt.Errorf("expected map, got %T", state)
	}

	conversationState, _ := m.Get("conversation")

	history, err := restoreMessageParts(conversationState)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to restore message parts: %w", err)
	}

	for _, result := range results {
		history = append(history, model.NewToolOutputPart(
			result.id,
			result.results,
			result.isError,
		))
	}
	return n.callAgent(ctx, request, conversation, history, responseLinks)
}

func (n *agentNode) callAgent(ctx context.Context, request conversation.Request, convo conversation.Conversation, convoState []model.MessagePart, responseLinks []*checkpoint.ResponseLink) (serializable.Value, []nodeAction, error) {
	log.Debug(ctx, "calling agent", "id", n.id)
	var requestTools []*externaltool.Definition

	toolDefs, err := n.toolProvider.GetAgentToolDefinitions(ctx, convo)
	if err != nil {
		log.Error(ctx, "failed to get agent tool definitions", "error", err)
		return nil, nil, err
	}
	requestTools = append(requestTools, toolDefs...)

	for _, responseLink := range responseLinks {
		link := n.mesh.links[LinkID(responseLink.LinkID)]
		response := link.responses[responseLink.ResponseName]
		linkURL := &url.URL{
			Scheme: "response-link",
			Path:   response.Name,
		}

		requestTools = append(requestTools, &externaltool.Definition{
			URL:         linkURL,
			Name:        response.Name,
			Description: response.Description,
			MessageType: messagetype.MessageTypeFromSerializableType(response.MessageType),
			Enabled:     binding.Const(true),
		})
	}

	for _, link := range n.links {
		linkURL := &url.URL{
			Scheme: "link",
			Path:   link.name,
		}
		requestTools = append(requestTools, &externaltool.Definition{
			URL:         linkURL,
			Name:        link.name,
			Description: link.description,
			MessageType: messagetype.MessageTypeFromSerializableType(link.messageType),
			Enabled:     link.enabledBinding,
		})
	}

	var cr collectReferencesEncoder
	for _, part := range convoState {
		part.EncodeMessagePart(&cr)
	}

	artifactHandles, err := convo.GetArtifacts(ctx)
	if err != nil {
		log.Error(ctx, "failed to get artifacts", "error", err)
		return nil, nil, err
	}

	visibleArtifactHandles := make([]artifact.Handle, 0, len(cr.refs))

	for _, handle := range artifactHandles {
		enabled := false
		for _, ref := range cr.refs {
			if ref.Type() == "artifact" && ref.ID() == handle.HandleID() {
				enabled = true
				break
			}
		}

		if enabled {
			visibleArtifactHandles = append(visibleArtifactHandles, handle)
		}
	}

	agentReq := &agent.Request{
		ModelSet:            n.mesh.modelSet,
		ConversationHistory: convoState,
		Memory:              convo.Memory(request.ID(), string(n.id)),
		Tools:               requestTools,
		Artifacts:           visibleArtifactHandles,
		Interactor: &conversationInteractor{
			req:  request,
			node: n,
		},
	}

	var agentResp *agent.Response
retryGrounding:
	for {
		resp, err := n.agent.HandleRequest(ctx, agentReq)

		if err != nil {
			log.Error(ctx, "failed to handle agent request", "error", err)
			return nil, nil, err
		}

		validActions := make([]*agent.Action, 0, len(resp.SelectedActions))
		var groundingErrorResponses []model.MessagePart
		for _, action := range resp.SelectedActions {
			if mt, ok := action.MessageType.(messagetype.InternalMessageType); ok {
				transformedInput, err := grounding.ValidateCitations(ctx, convo, resp.ConversationHistory, action.Input, mt.ToSerializableType())
				if err != nil {
					groundingErrorResponses = append(
						groundingErrorResponses,
						model.NewToolOutputPart(
							action.CallID,
							[]serializable.Value{serializable.VString(err.Error())},
							true,
						),
					)
				} else {
					action.Input = transformedInput.(serializable.VMap)
					validActions = append(validActions, action)
				}
			} else {
				validActions = append(validActions, action)
			}
		}

		if len(groundingErrorResponses) > 0 {
			newHistory := make([]model.MessagePart, 0, len(resp.ConversationHistory)+len(groundingErrorResponses))
			newHistory = append(newHistory, resp.ConversationHistory...)
			newHistory = append(newHistory, groundingErrorResponses...)
			for _, action := range validActions {
				newHistory = append(
					newHistory,
					model.NewToolOutputPart(
						action.CallID,
						[]serializable.Value{serializable.VString("An error in another tool's citations prevented execution of this tool. Correct that error and try again.")},
						true,
					),
				)
			}
			agentReq.ConversationHistory = newHistory
			continue retryGrounding
		}

		agentResp = resp
		break
	}

	var enc messageStateEncoder
	for _, item := range agentResp.ConversationHistory {
		item.EncodeMessagePart(&enc)
	}
	if enc.err != nil {
		log.Error(ctx, "failed to encode conversation history", "error", enc.err)
		return nil, nil, enc.err
	}

	var actions []nodeAction

	for _, sa := range agentResp.SelectedActions {
		action, err := n.translateAgentAction(sa, responseLinks)
		if err != nil {
			log.Error(ctx, "failed to translate agent action", "error", err)
			return nil, nil, err
		}
		actions = append(actions, action)
	}

	if n.includeConversationHistory {
		err := convo.UpdateAttachment(ctx, fmt.Sprintf("conversation_history_%s", n.id), func(ctx context.Context, data serializable.Value) (serializable.Value, error) {
			return serializable.NewList(enc.vals...), nil
		})
		if err != nil {
			log.Error(ctx, "failed to update conversation history", "error", err)
			return nil, nil, err
		}
	}

	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "conversation",
			Value: serializable.NewList(enc.vals...),
		},
	), actions, nil
}

func (n *agentNode) translateAgentAction(selectedAction *agent.Action, responseLinks []*checkpoint.ResponseLink) (nodeAction, error) {
	switch selectedAction.ToolURL.Scheme {
	case "link":
		// Traversing a named link
		for _, link := range n.links {
			if link.name == selectedAction.ToolURL.Path {
				return &traversalAction{
					id:      selectedAction.CallID,
					message: selectedAction.Input,
					link:    link,
				}, nil
			}
		}
		return nil, fmt.Errorf("unknown link: %s", selectedAction.ToolURL.Path)
	case "response-link":
		// Traversing a response link
		for _, respLink := range responseLinks {
			if respLink.ResponseName == selectedAction.ToolURL.Path {
				return &respondAction{
					id:           selectedAction.CallID,
					responseLink: respLink,
					results: []serializable.Value{
						selectedAction.Input,
					},
				}, nil
			}
		}
		return nil, fmt.Errorf("unknown response link: %s", selectedAction.ToolURL.Path)
	default:
		// Calling an external tool
		return &callToolAction{
			id:      selectedAction.CallID,
			toolURL: selectedAction.ToolURL,
			message: selectedAction.Input,
		}, nil
	}
}

func restoreMessageParts(v serializable.Value) ([]model.MessagePart, error) {
	list, ok := v.(serializable.VList)
	if !ok {
		return nil, fmt.Errorf("expected list, got %T", v)
	}

	parts := make([]model.MessagePart, 0, list.LengthHint())

	var iterErr error
	for i, item := range list.Items(&iterErr) {
		m, ok := item.(serializable.VMap)
		if !ok {
			return nil, fmt.Errorf("expected map at index %d, got %T", i, item)
		}

		itemType, _ := serializable.GetMapValue[string](m, "type")
		switch itemType {
		case "user_prompt":
			data, ok := serializable.GetMapValue[serializable.Value](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in user_prompt item")
			}
			parts = append(parts, model.NewUserMessagePart(data))
		case "model_response":
			data, ok := serializable.GetMapValue[serializable.Value](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in model_response_text item")
			}
			mrp, err := serde.Decode[model.ModelResponsePart](data)
			if err != nil {
				return nil, fmt.Errorf("failed to decode model response part: %w", err)
			}
			parts = append(parts, mrp)
		case "tool_output":
			data, ok := serializable.GetMapValue[serializable.VMap](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in tool_output item")
			}
			callID, ok := serializable.GetMapValue[string](data, "call_id")
			if !ok {
				return nil, fmt.Errorf("missing call_id field in tool_output item")
			}
			output, ok := serializable.GetMapValue[serializable.VList](data, "output")
			if !ok {
				return nil, fmt.Errorf("missing output field in tool_output item")
			}

			outputBlocks := make([]serializable.Value, 0, output.LengthHint())
			var iterErr error
			for _, item := range output.Items(&iterErr) {
				outputBlocks = append(outputBlocks, item)
			}

			isError, ok := serializable.GetMapValue[bool](data, "is_error")
			if !ok {
				return nil, fmt.Errorf("missing is_error field in tool_output item")
			}
			parts = append(parts, model.NewToolOutputPart(callID, outputBlocks, isError))
		default:
			return nil, fmt.Errorf("unknown message state type: %s", itemType)
		}
	}
	return parts, nil
}

type completeToolCallsEncoder struct {
	model.NullMessagePartEncoder
	uncompletedCalls map[string]struct{}
}

func (e *completeToolCallsEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	delete(e.uncompletedCalls, callID)
}

type messageStateEncoder struct {
	model.NullMessagePartEncoder
	err  error
	vals []serializable.Value
}

func (e *messageStateEncoder) EncodeUserPromptPart(data serializable.Value) {
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("user_prompt"),
		},
		serializable.ObjectProperty{
			Key:   "data",
			Value: data,
		},
	))
}

func (e *messageStateEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	encoded, err := serde.Encode(part)
	if err != nil {
		e.err = fmt.Errorf("failed to encode model response part: %w", err)
	}
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("model_response"),
		},
		serializable.ObjectProperty{
			Key:   "data",
			Value: encoded,
		},
	))
}

func (e *messageStateEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("tool_output"),
		},
		serializable.ObjectProperty{
			Key: "data",
			Value: serializable.NewMap(
				serializable.ObjectProperty{
					Key:   "call_id",
					Value: serializable.VString(callID),
				},
				serializable.ObjectProperty{
					Key:   "output",
					Value: serializable.NewList(output...),
				},
				serializable.ObjectProperty{
					Key:   "is_error",
					Value: serializable.VBool(isError),
				},
			),
		},
	))
}

type collectReferencesEncoder struct {
	model.NullMessagePartEncoder
	refs []serializable.VReference
}

func (e *collectReferencesEncoder) String(v string) {}
func (e *collectReferencesEncoder) Bool(v bool)     {}
func (e *collectReferencesEncoder) Int(v int)       {}
func (e *collectReferencesEncoder) Float(v float64) {}

func (e *collectReferencesEncoder) EncodeUserPromptPart(data serializable.Value) {
	data.Encode(e)
}

func (e *collectReferencesEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	for _, item := range output {
		if item != nil {
			item.Encode(e)
		}
	}
}

func (e *collectReferencesEncoder) List(v serializable.VList) {
	for _, item := range v.Items(nil) {
		if item != nil {
			item.Encode(e)
		}
	}
}
func (e *collectReferencesEncoder) Map(v serializable.VMap) {
	for _, item := range v.Items() {
		if item != nil {
			item.Encode(e)
		}
	}
}
func (e *collectReferencesEncoder) Reference(v serializable.VReference) {
	e.refs = append(e.refs, v)
}

type conversationInteractor struct {
	req  conversation.Request
	node *agentNode
}

func (ci *conversationInteractor) SendMessage(ctx context.Context, message string) error {
	if ci.node.sendMessagesToUser {
		return ci.req.AddMessage(ctx, serializable.VString(message))
	}
	return nil
}
func (ci *conversationInteractor) SendThinking(ctx context.Context, thinking string) error {
	if ci.node.sendThinkingToUser {
		return ci.req.AddThinking(ctx, serializable.VString(thinking))
	}
	return nil
}
