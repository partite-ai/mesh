package mesh

import (
	"context"
	"fmt"
	"net/url"
	"time"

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

// An AgentContextProvider contributes what an agent gets for one turn: the
// tools it can call, and the parts that go in its prompt.
//
// It is the extension point for anything an agent reads or acts on that the
// mesh does not provide itself. A provider returns runtime types, so the
// runtime can pass message parts along without reading them or knowing where
// they came from.
//
// Both methods are called once per turn, with the conversation and request the
// turn belongs to and the input the agent was entered with. A provider with
// nothing of one kind returns an empty slice for it.
//
// A turn covers every call the agent makes to the model, including the ones to
// read a tool's output. What a provider returns is built when the agent is
// entered and kept for the whole turn, so the second call to the model starts
// with the same bytes as the first.
type AgentContextProvider interface {
	GetAgentToolDefinitions(ctx context.Context, conversation conversation.Conversation, request conversation.Request) ([]*externaltool.Definition, error)
	GetAgentContextParts(ctx context.Context, conversation conversation.Conversation, request conversation.Request, input serializable.Value) ([]model.MessagePart, error)
}

// A MultiContextProvider is one agent's providers, read as one.
type MultiContextProvider []AgentContextProvider

func (mtp MultiContextProvider) GetAgentToolDefinitions(ctx context.Context, conversation conversation.Conversation, request conversation.Request) ([]*externaltool.Definition, error) {
	var tools []*externaltool.Definition
	for _, provider := range mtp {
		providerTools, err := provider.GetAgentToolDefinitions(ctx, conversation, request)
		if err != nil {
			return nil, err
		}
		tools = append(tools, providerTools...)
	}
	return tools, nil
}

func (mtp MultiContextProvider) GetAgentContextParts(ctx context.Context, conversation conversation.Conversation, request conversation.Request, input serializable.Value) ([]model.MessagePart, error) {
	var parts []model.MessagePart
	for _, provider := range mtp {
		providerParts, err := provider.GetAgentContextParts(ctx, conversation, request, input)
		if err != nil {
			return nil, err
		}
		parts = append(parts, providerParts...)
	}
	return parts, nil
}

type agentNode struct {
	id                 NodeID
	mesh               *Mesh
	agent              AgentNodeHandler
	contextProvider    AgentContextProvider
	links              []*link
	sendThinkingToUser bool
	sendMessagesToUser bool
}

var _ Node = &agentNode{}

func (n *agentNode) nodeID() NodeID {
	return n.id
}

func (n *agentNode) enter(ctx context.Context, convo conversation.Conversation, request conversation.Request, responseLinks []*checkpoint.ResponseLink, input serializable.Value) (serializable.Value, []nodeAction, error) {
	log.Debug(ctx, "entering agent node", "id", n.id)
	// What the providers put in this turn's prompt, such as what the agent
	// remembers. The runtime passes the parts along without reading them.
	//
	// They go before the input they were recalled for, and in the conversation
	// rather than the system prompt: a record distilled from what was said
	// should carry no more weight than what was said. They are built once,
	// here, and kept in the node state for every later call of the turn. A
	// provider that read memory again between two tool calls would produce a
	// different prompt each time.
	contextParts, err := n.contextProvider.GetAgentContextParts(ctx, convo, request, input)
	if err != nil {
		log.Error(ctx, "failed to get agent context parts", "error", err)
		return nil, nil, err
	}

	convoState := append(contextParts, model.NewUserMessagePart(input))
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

	toolDefs, err := n.contextProvider.GetAgentToolDefinitions(ctx, convo, request)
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

	// The agent's bindings read the tags of this request and of its
	// conversation. A tool call answered later looks its request's tags up
	// again, because the call carries the request ID rather than the request.
	requestTags, err := convo.RequestTags(ctx, request.ID())
	if err != nil {
		return nil, nil, fmt.Errorf("read the tags of a request: %w", err)
	}

	agentReq := &agent.Request{
		ModelSet:            n.mesh.modelSet,
		ConversationHistory: convoState,
		Tools:               requestTools,
		Artifacts:           visibleArtifactHandles,
		ConversationTags:    convo.Tags(),
		RequestTags:         requestTags,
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
		case "memory":
			data, ok := serializable.GetMapValue[serializable.VMap](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in memory item")
			}
			description, _ := serializable.GetMapValue[string](data, "description")
			held, ok := serializable.GetMapValue[serializable.VList](data, "records")
			if !ok {
				return nil, fmt.Errorf("missing records field in memory item")
			}
			records := make([]model.MemoryRecord, 0, held.LengthHint())
			var recordErr error
			for j, item := range held.Items(&recordErr) {
				r, ok := item.(serializable.VMap)
				if !ok {
					return nil, fmt.Errorf("expected map at record %d, got %T", j, item)
				}
				kind, _ := serializable.GetMapValue[string](r, "kind")
				text, _ := serializable.GetMapValue[string](r, "text")
				id, _ := serializable.GetMapValue[string](r, "id")
				topic, _ := serializable.GetMapValue[string](r, "topic")
				speaker, _ := serializable.GetMapValue[string](r, "speaker")
				at, _ := serializable.GetMapValue[string](r, "at")
				from, _ := serializable.GetMapValue[string](r, "from")
				until, _ := serializable.GetMapValue[string](r, "until")
				records = append(records, model.MemoryRecord{
					Kind:    model.MemoryKind(kind),
					Text:    text,
					ID:      id,
					Topic:   topic,
					Speaker: speaker,
					At:      restoreTime(at),
					From:    restoreTime(from),
					Until:   restoreTime(until),
				})
			}
			if recordErr != nil {
				return nil, recordErr
			}
			parts = append(parts, model.NewMemoryPart(description, records))
		case "conversation_history":
			data, ok := serializable.GetMapValue[serializable.VMap](m, "data")
			if !ok {
				return nil, fmt.Errorf("missing data field in conversation_history item")
			}
			held, ok := serializable.GetMapValue[serializable.VList](data, "turns")
			if !ok {
				return nil, fmt.Errorf("missing turns field in conversation_history item")
			}
			turns := make([]model.ConversationTurn, 0, held.LengthHint())
			var turnErr error
			for j, item := range held.Items(&turnErr) {
				r, ok := item.(serializable.VMap)
				if !ok {
					return nil, fmt.Errorf("expected map at turn %d, got %T", j, item)
				}
				role, _ := serializable.GetMapValue[string](r, "role")
				content, _ := serializable.GetMapValue[string](r, "content")
				sequence, _ := serializable.GetMapValue[int64](r, "sequence")
				name, _ := serializable.GetMapValue[string](r, "name")
				at, _ := serializable.GetMapValue[string](r, "at")
				partial, _ := serializable.GetMapValue[bool](r, "partial")
				turns = append(turns, model.ConversationTurn{
					Role:     model.SpeakerRole(role),
					Content:  content,
					Sequence: sequence,
					Name:     name,
					At:       restoreTime(at),
					Partial:  partial,
				})
			}
			if turnErr != nil {
				return nil, turnErr
			}
			parts = append(parts, model.NewConversationHistoryPart(turns))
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

// EncodeMemoryPart saves what a recall found in the node state, so every call
// of the turn gets the same records. On resume the part is rebuilt from this
// without asking any provider again.
func (e *messageStateEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	held := make([]serializable.Value, 0, len(records))
	for _, record := range records {
		held = append(held, serializable.NewMap(
			serializable.ObjectProperty{Key: "kind", Value: serializable.VString(string(record.Kind))},
			serializable.ObjectProperty{Key: "text", Value: serializable.VString(record.Text)},
			serializable.ObjectProperty{Key: "id", Value: serializable.VString(record.ID)},
			serializable.ObjectProperty{Key: "topic", Value: serializable.VString(record.Topic)},
			serializable.ObjectProperty{Key: "speaker", Value: serializable.VString(record.Speaker)},
			serializable.ObjectProperty{Key: "at", Value: serializable.VString(storeTime(record.At))},
			serializable.ObjectProperty{Key: "from", Value: serializable.VString(storeTime(record.From))},
			serializable.ObjectProperty{Key: "until", Value: serializable.VString(storeTime(record.Until))},
		))
	}
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("memory"),
		},
		serializable.ObjectProperty{
			Key: "data",
			Value: serializable.NewMap(
				serializable.ObjectProperty{Key: "description", Value: serializable.VString(description)},
				serializable.ObjectProperty{Key: "records", Value: serializable.NewList(held...)},
			),
		},
	))
}

// EncodeConversationHistoryPart saves what was said in the node state, the same
// way as the memory part above.
func (e *messageStateEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	held := make([]serializable.Value, 0, len(turns))
	for _, turn := range turns {
		held = append(held, serializable.NewMap(
			serializable.ObjectProperty{Key: "role", Value: serializable.VString(string(turn.Role))},
			serializable.ObjectProperty{Key: "content", Value: serializable.VString(turn.Content)},
			serializable.ObjectProperty{Key: "sequence", Value: serializable.VInt(turn.Sequence)},
			serializable.ObjectProperty{Key: "name", Value: serializable.VString(turn.Name)},
			serializable.ObjectProperty{Key: "at", Value: serializable.VString(storeTime(turn.At))},
			serializable.ObjectProperty{Key: "partial", Value: serializable.VBool(turn.Partial)},
		))
	}
	e.vals = append(e.vals, serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "type",
			Value: serializable.VString("conversation_history"),
		},
		serializable.ObjectProperty{
			Key: "data",
			Value: serializable.NewMap(
				serializable.ObjectProperty{Key: "turns", Value: serializable.NewList(held...)},
			),
		},
	))
}

// storeTime writes a time, or nothing if it is unset.
func storeTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339)
}

// restoreTime reads back what storeTime wrote.
func restoreTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return at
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
