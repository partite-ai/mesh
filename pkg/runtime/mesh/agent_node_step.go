package mesh

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/grounding"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

// The backoff for a model error that is retried when the provider gives no time
// to retry at: it starts at retryBackoffStart and doubles up to retryBackoffCap.
const (
	retryBackoffStart = time.Second
	retryBackoffCap   = time.Minute
)

// agentStep is one call to the model, made from a checkpoint of an agent node.
type agentStep struct {
	node      *agentNode
	convo     conversation.Conversation
	requestID conversation.RequestID
	cp        *checkpoint.State

	// What Resolve read.
	history      *agentHistory
	toolOutputs  []model.MessagePart
	resources    []*resource.Resource
	assets       map[string]*resource.Content
	agentContext agentcontext.Context
	trace        *trace.Deferred

	// What Perform did. newParts are what this call adds to the history before
	// the model's response: the context parts and the input on the first call,
	// the outputs of the actions it waited on, and the tools that became
	// available.
	newParts []model.MessagePart
	// offeredTools are the names of the tools in the tool list of the
	// entry's first call, set when this call is that call.
	offeredTools []string
	prompt       *agentPrompt
	response     []model.ModelResponsePart
	err          error
}

func (n *agentNode) resolveStep(ctx context.Context, nc *nodeContext, cp *checkpoint.State) (Work, error) {
	m := n.mesh
	if m.maxIterations > 0 {
		steps, err := m.checkpointer.CountSteps(ctx, nc.convo, cp.RequestID)
		if err != nil {
			return nil, err
		}
		if steps >= m.maxIterations {
			return &failedStep{
				mesh:       m,
				convo:      nc.convo,
				requestID:  cp.RequestID,
				checkpoint: cp.ID,
				cause:      fmt.Errorf("max iterations exceeded"),
			}, nil
		}
	}

	values, err := m.checkpointer.History(ctx, nc.convo, cp.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to read the history of checkpoint %s: %w", cp.ID, err)
	}
	history, err := restoreAgentHistory(values)
	if err != nil {
		return nil, fmt.Errorf("failed to restore the history of checkpoint %s: %w", cp.ID, err)
	}

	results := cp.OrderedResults()
	toolOutputs := make([]model.MessagePart, 0, len(results))
	referenced := make([]serializable.Value, 0, len(values)+len(results)+1)
	referenced = append(referenced, values...)
	for _, r := range results {
		toolOutputs = append(toolOutputs, model.NewToolOutputPart(r.ActionID, r.Results, r.IsError))
		referenced = append(referenced, r.Results...)
	}

	if err := m.checkToolFailures(history.parts, toolOutputs); err != nil {
		return &failedStep{
			mesh:       m,
			convo:      nc.convo,
			requestID:  cp.RequestID,
			checkpoint: cp.ID,
			cause:      err,
		}, nil
	}

	resources, err := nc.convo.Resources(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get resources: %w", err)
	}

	// The prompt shows the content of the assets it refers to. They are read
	// here, with the rest of what the call is built from, because the call
	// itself runs with no transaction open.
	assets, err := readReferencedAssets(ctx, nc.convo, resources, referenced)
	if err != nil {
		return nil, err
	}

	var agentContext agentcontext.Context = agentcontext.Static{}
	if n.contextProvider != nil {
		agentContext, err = n.contextProvider.PrepareAgentContext(ctx, nc.convo, cp.RequestID)
		if err != nil {
			return nil, err
		}
	}

	return &agentStep{
		node:         n,
		convo:        nc.convo,
		requestID:    cp.RequestID,
		cp:           cp,
		history:      history,
		toolOutputs:  toolOutputs,
		resources:    resources,
		assets:       assets,
		agentContext: agentContext,
		trace:        trace.Defer(ctx),
	}, nil
}

func (s *agentStep) Perform(ctx context.Context) error {
	ctx = s.trace.Context(ctx)
	s.err = catchPanic(ctx, func() error {
		return s.perform(ctx)
	})
	return s.err
}

func (s *agentStep) perform(ctx context.Context) error {
	n := s.node
	log.Debug(ctx, "calling agent", "id", n.id)

	// The outputs of the actions are always kept, so a call that fails before
	// it reaches the model does not lose them.
	s.newParts = s.toolOutputs

	var started []model.MessagePart
	if !s.history.started() {
		// What the providers put in the prompt, such as what the agent
		// remembers, goes before the input it was recalled for, and in the
		// conversation rather than the system prompt: a record distilled from
		// what was said should carry no more weight than what was said. A
		// system instructions part is the exception, since the encoders put it
		// in the system prompt wherever it is.
		contextParts, err := s.agentContext.ContextParts(ctx, s.history.input)
		if err != nil {
			log.Error(ctx, "failed to get agent context parts", "error", err)
			return err
		}
		started = append(contextParts, model.NewUserMessagePart(s.history.input))
	}

	toolDefs, err := s.agentContext.ToolDefinitions(ctx)
	if err != nil {
		log.Error(ctx, "failed to get agent tool definitions", "error", err)
		return err
	}

	tools := append(toolDefs, n.linkTools()...)
	offered := s.history.offeredTools
	if !s.history.started() {
		offered = make([]string, len(tools))
		for i, def := range tools {
			offered[i] = def.Name
		}
		s.offeredTools = offered
	}

	newParts := make([]model.MessagePart, 0, len(started)+len(s.toolOutputs))
	newParts = append(newParts, started...)
	newParts = append(newParts, s.toolOutputs...)
	state := make([]model.MessagePart, 0, len(s.history.parts)+len(newParts))
	state = append(state, s.history.parts...)
	state = append(state, newParts...)

	// A tool the agent wasn't offered before in this entry, in the tool list
	// or the history, is defined at the end of the history, where it became
	// available.
	definitions := newToolDefinitions(state, offered, tools)
	newParts = append(newParts, definitions...)
	state = append(state, definitions...)
	s.newParts = newParts

	s.prompt = n.config.buildPrompt(ctx, &promptInput{
		History:              state,
		Tools:                tools,
		ResponseTools:        n.responseTools(s.cp.ResponseLinks),
		Resources:            model.NewResources(ctx, s.resources, s.readAsset, 0),
		SendProgressMessages: n.sendMessagesToUser,
	})

	trace.AddUserMessage(ctx, trace.UserMessage{Parts: s.prompt.parts, Tools: s.prompt.tools})
	m := n.mesh.modelSet.ModelFor(ctx, n.config.complexity, n.config.tags)
	agentCtx := trace.AgentStart(ctx)
	response, err := m.HandleRequest(agentCtx, model.NewRequest(s.prompt.parts...))
	if err != nil {
		trace.AgentError(agentCtx, response, err)
		return err
	}
	trace.AgentEnd(agentCtx, response)
	s.response = response
	return nil
}

// encodeNewParts encodes parts this call adds to the history, after the
// record of the tools offered when this call is the entry's first.
func (s *agentStep) encodeNewParts(parts []model.MessagePart) ([]serializable.Value, error) {
	encoded, err := encodeMessageParts(parts)
	if err != nil || s.offeredTools == nil {
		return encoded, err
	}
	return append([]serializable.Value{offeredToolsPart(s.offeredTools)}, encoded...), nil
}

func (s *agentStep) readAsset(_ context.Context, id string) (*resource.Content, error) {
	content, ok := s.assets[id]
	if !ok {
		return nil, fmt.Errorf("asset %s was not read for this call", id)
	}
	return content, nil
}

func (s *agentStep) Commit(ctx context.Context) error {
	m := s.node.mesh
	return m.commit(ctx, s.convo, s.requestID, s.cp.ID, func(ctx context.Context, n *nodeContext) error {
		st, err := m.checkpointer.Load(ctx, s.convo, s.cp.ID)
		if err != nil {
			return err
		}
		if !st.StepDue() {
			return checkpoint.ErrNotDue
		}
		if err := s.trace.Flush(ctx); err != nil {
			return fmt.Errorf("failed to write the trace of a call: %w", err)
		}
		if s.err != nil {
			return s.commitError(ctx, n)
		}
		return s.commitResponse(ctx, n)
	})
}

// commitError records a call that failed. A model error that is retried writes
// a failure checkpoint and schedules the call again; any other error ends the
// request.
func (s *agentStep) commitError(ctx context.Context, n *nodeContext) error {
	if !modelErrorIsRetried(s.err) {
		log.Error(ctx, "failed to handle agent request", "error", s.err)
		return failRequest(ctx, n, s.err)
	}

	attempt := 1
	if s.cp.Failure != nil {
		attempt = s.cp.Failure.Attempt + 1
	}
	retryAt := modelRetryTime(s.err, attempt)
	log.Info(ctx, "model call failed, retrying", "error", s.err, "attempt", attempt, "retryAt", retryAt)

	parts, err := s.encodeNewParts(s.newParts)
	if err != nil {
		return err
	}
	child, err := n.addCheckpoint(ctx, &checkpoint.New{
		NodeID:        string(s.node.id),
		ResponseLinks: s.cp.ResponseLinks,
		Parent:        s.cp.ID,
		Failure: &checkpoint.Failure{
			Error:   s.err.Error(),
			RetryAt: retryAt,
			Attempt: attempt,
		},
		Parts: parts,
	})
	if err != nil {
		return err
	}
	return n.dispatch(ctx, checkpoint.StepToken(child), retryAt)
}

// modelErrorIsRetried reports whether a call that failed with err is tried again: the
// model provider said the error is transient, or the call ran out of time.
func modelErrorIsRetried(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var merr model.ModelError
	return errors.As(err, &merr) && merr.IsTransient()
}

// modelRetryTime is when to try a call again: when the provider said to, or after a
// backoff that doubles with each failure in a row, up to a cap.
func modelRetryTime(err error, attempt int) time.Time {
	now := time.Now()
	var rerr model.RetryableModelError
	if errors.As(err, &rerr) && rerr.RetryAt().After(now) {
		return rerr.RetryAt()
	}
	backoff := retryBackoffStart
	for i := 1; i < attempt && backoff < retryBackoffCap; i++ {
		backoff *= 2
	}
	return now.Add(min(backoff, retryBackoffCap))
}

func (s *agentStep) commitResponse(ctx context.Context, n *nodeContext) error {
	interp := interpretResponse(ctx, s.prompt, s.response)

	history := make([]model.MessagePart, 0, len(s.history.parts)+len(s.newParts)+len(s.response)+len(interp.followUp))
	history = append(history, s.history.parts...)
	history = append(history, s.newParts...)
	for _, part := range s.response {
		history = append(history, part)
	}
	history = append(history, interp.followUp...)

	if !interp.reprompt() {
		s.checkCitations(ctx, interp, history)
	}

	parts := make([]model.MessagePart, 0, len(s.newParts)+len(s.response)+len(interp.followUp))
	parts = append(parts, s.newParts...)
	for _, part := range s.response {
		parts = append(parts, part)
	}
	parts = append(parts, interp.followUp...)
	encoded, err := s.encodeNewParts(parts)
	if err != nil {
		log.Error(ctx, "failed to encode conversation history", "error", err)
		return err
	}

	if interp.reprompt() {
		child, err := n.addCheckpoint(ctx, &checkpoint.New{
			NodeID:        string(s.node.id),
			ResponseLinks: s.cp.ResponseLinks,
			Parent:        s.cp.ID,
			Parts:         encoded,
		})
		if err != nil {
			return err
		}
		return n.dispatch(ctx, checkpoint.StepToken(child), time.Time{})
	}

	for _, part := range interp.progress {
		if err := s.sendProgress(ctx, n, part); err != nil {
			return err
		}
	}
	return s.commitActions(ctx, n, interp.actions, encoded)
}

// checkCitations checks the citations of each action that takes them. If any
// is wrong, no action is taken: the model is asked again, with the errors.
func (s *agentStep) checkCitations(ctx context.Context, interp *interpretation, history []model.MessagePart) {
	valid := make([]*selectedAction, 0, len(interp.actions))
	var errorOutputs []model.MessagePart
	for _, action := range interp.actions {
		mt, ok := action.messageType.(messagetype.InternalMessageType)
		if !ok {
			valid = append(valid, action)
			continue
		}
		transformed, err := grounding.ValidateCitations(ctx, s.convo, history, action.input, mt.ToSerializableType())
		if err != nil {
			errorOutputs = append(errorOutputs, model.NewToolOutputPart(
				action.callID,
				[]serializable.Value{serializable.VString(err.Error())},
				true,
			))
			continue
		}
		action.input = transformed.(serializable.VMap)
		valid = append(valid, action)
	}
	if len(errorOutputs) == 0 {
		return
	}

	interp.followUp = append(interp.followUp, errorOutputs...)
	for _, action := range valid {
		interp.followUp = append(interp.followUp, model.NewToolOutputPart(
			action.callID,
			[]serializable.Value{serializable.VString("An error in another tool's citations prevented execution of this tool. Correct that error and try again.")},
			true,
		))
	}
	interp.actions = nil
	interp.progress = nil
}

func (s *agentStep) sendProgress(ctx context.Context, n *nodeContext, part model.ModelResponsePart) error {
	switch v := part.(type) {
	case model.ModelResponsePartText:
		if s.node.sendMessagesToUser {
			return n.req.AddMessage(ctx, serializable.VString(v.GetText()))
		}
	case model.ModelResponsePartThinking:
		// A thinking block can have no text, such as an OpenAI reasoning item
		// with no summary. It has nothing to show.
		if thoughts := v.GetThoughts(); s.node.sendThinkingToUser && strings.TrimSpace(thoughts) != "" {
			return n.req.AddThinking(ctx, serializable.VString(thoughts))
		}
	}
	return nil
}

// commitActions writes the checkpoint that holds the actions the model
// selected, and starts each of them.
func (s *agentStep) commitActions(ctx context.Context, n *nodeContext, selected []*selectedAction, parts []serializable.Value) error {
	type started struct {
		action  *checkpoint.Action
		final   bool
		refused bool
	}

	all := make([]started, 0, len(selected))
	finalCheckpoint := false
	for _, sa := range selected {
		action, final, err := s.node.translateAction(sa, s.cp.ResponseLinks)
		if err != nil {
			log.Error(ctx, "failed to translate agent action", "error", err)
			return err
		}
		// An action that ends the node entry cannot run beside others.
		refused := final && len(selected) != 1
		if final && !refused {
			finalCheckpoint = true
		}
		all = append(all, started{action: action, final: final, refused: refused})
	}

	actions := make([]*checkpoint.Action, 0, len(all))
	for _, a := range all {
		actions = append(actions, a.action)
	}
	child, err := n.addCheckpoint(ctx, &checkpoint.New{
		NodeID:        string(s.node.id),
		ResponseLinks: s.cp.ResponseLinks,
		Parent:        s.cp.ID,
		Final:         finalCheckpoint,
		Parts:         parts,
		Actions:       actions,
	})
	if err != nil {
		return err
	}

	m := s.node.mesh
	for _, a := range all {
		action := a.action
		switch {
		case a.refused:
			err = m.checkpointer.AddResult(ctx, s.convo, child, &checkpoint.Result{
				ActionID: action.ActionID,
				Results:  []serializable.Value{serializable.VString("this tool cannot be used in parallel with other tools")},
				IsError:  true,
			})
		case action.ActionType == checkpoint.ActionTypeCallTool:
			err = n.dispatch(ctx, checkpoint.ToolCallToken(child, action.ActionID), time.Time{})
		case action.ActionType == checkpoint.ActionTypeExecuteAgent:
			linkID, _ := action.Target.(serializable.VString)
			l, ok := s.node.link(string(linkID))
			if !ok {
				return fmt.Errorf("unknown link: %s", linkID)
			}
			err = m.enterLink(ctx, n, child, action.ActionID, l, action.Input, s.cp.ResponseLinks)
		case action.ActionType == checkpoint.ActionTypeRespond:
			err = s.respond(ctx, n, action)
		}
		if err != nil {
			return err
		}
	}

	if finalCheckpoint {
		return nil
	}
	st, err := m.checkpointer.Load(ctx, s.convo, child)
	if err != nil {
		return err
	}
	if st.StepDue() {
		return n.dispatch(ctx, checkpoint.StepToken(child), time.Time{})
	}
	return nil
}

// respond completes the action this node entry was answering.
func (s *agentStep) respond(ctx context.Context, n *nodeContext, action *checkpoint.Action) error {
	cp, _ := serializable.GetMapValue[string](action.Target, "checkpoint_id")
	actionID, _ := serializable.GetMapValue[string](action.Target, "action_id")
	return s.node.mesh.join(ctx, n, checkpoint.ID(cp), &checkpoint.Result{
		ActionID: actionID,
		Results:  []serializable.Value{action.Input},
	})
}

// linkTools are the node's links, offered as tools.
func (n *agentNode) linkTools() []*externaltool.Definition {
	tools := make([]*externaltool.Definition, 0, len(n.links))
	for _, l := range n.links {
		tools = append(tools, &externaltool.Definition{
			URL:         &url.URL{Scheme: "link", Path: l.name},
			Name:        l.name,
			Description: l.description,
			MessageType: messagetype.MessageTypeFromSerializableType(l.messageType),
		})
	}
	return tools
}

// responseTools end the node entry. The agent is told to finish by calling one
// of them, so it gets them apart from the rest.
func (n *agentNode) responseTools(responseLinks []*checkpoint.ResponseLink) []*externaltool.Definition {
	tools := make([]*externaltool.Definition, 0, len(responseLinks))
	for _, rl := range responseLinks {
		l := n.mesh.links[LinkID(rl.LinkID)]
		response := l.responses[rl.ResponseName]
		tools = append(tools, &externaltool.Definition{
			URL:         &url.URL{Scheme: "response-link", Path: response.Name},
			Name:        response.Name,
			Description: response.Description,
			MessageType: messagetype.MessageTypeFromSerializableType(response.MessageType),
		})
	}
	return tools
}

// readReferencedAssets reads the assets the values refer to: by an asset
// reference, or by a reference to a resource that holds its bytes in an asset.
func readReferencedAssets(ctx context.Context, convo conversation.Conversation, resources []*resource.Resource, values []serializable.Value) (map[string]*resource.Content, error) {
	byHandle := make(map[string]*resource.Resource, len(resources))
	for _, r := range resources {
		byHandle[r.Handle] = r
	}
	ids := make(map[string]bool)
	var visit func(v serializable.Value)
	visit = func(v serializable.Value) {
		switch t := v.(type) {
		case serializable.VReference:
			switch t.Type() {
			case resource.AssetReferenceType:
				ids[t.ID()] = true
			case resource.ReferenceType:
				if held, ok := byHandle[t.ID()]; ok {
					if id, ok := resource.AssetOf(&held.Descriptor); ok {
						ids[id] = true
					}
				}
			}
		case serializable.VMap:
			for _, item := range t.Items() {
				visit(item)
			}
		case serializable.VList:
			var err error
			for _, item := range t.Items(&err) {
				visit(item)
			}
		}
	}
	for _, v := range values {
		visit(v)
	}

	read := assetReader(convo)
	assets := make(map[string]*resource.Content, len(ids))
	for id := range ids {
		content, err := read(ctx, id)
		if errors.Is(err, asset.ErrNotFound) {
			// The asset was deleted. The prompt says so in its place, and
			// the rest of the conversation carries on.
			content = &resource.Content{MimeType: "text/plain", Text: unavailableContent}
		} else if err != nil {
			return nil, fmt.Errorf("failed to read asset %s: %w", id, err)
		}
		assets[id] = content
	}
	return assets, nil
}

// unavailableContent is shown in place of an asset that was deleted.
const unavailableContent = "[this content is no longer available]"
