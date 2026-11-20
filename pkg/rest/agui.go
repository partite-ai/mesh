package rest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

// AGUIAPI serves the AG-UI protocol (https://docs.ag-ui.com) over the
// conversation runtime. A thread is a conversation, found by its external ID,
// and a run is one request.
type AGUIAPI struct {
	db             *tx.DB
	meshProvider   MeshProvider
	convoStore     *runtime.ConversationStore
	channelQueries convdb.NotificationChannelQueries
	boundaries     boundaryChecker
	router         http.Handler
}

func NewAGUIAPI(db *tx.DB, meshProvider MeshProvider, convoStore *runtime.ConversationStore, boundaries BoundarySource, decisions DecisionRecorder) *AGUIAPI {
	mux := http.NewServeMux()
	a := &AGUIAPI{
		db:             db,
		meshProvider:   meshProvider,
		convoStore:     convoStore,
		channelQueries: convdb.NewNotificationChannelQueries(db),
		boundaries:     boundaryChecker{source: boundaries},
		router:         recordDecisions(decisions, mux),
	}
	// A run names the mesh version or route it runs on, and may bind the run
	// to one of its intents.
	for _, target := range pathTargets {
		mux.HandleFunc("POST /agui"+target, a.handleRun)
		mux.HandleFunc("POST /agui"+target+"/intents/{intent_name}", a.handleRun)
	}
	return a
}

func (a *AGUIAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.router.ServeHTTP(w, r)
}

// aguiRunInput is the part of an AG-UI RunAgentInput that the runtime reads.
// The runtime keeps the conversation history itself, so it reads only the
// last message.
type aguiRunInput struct {
	ThreadID       string            `json:"threadId"`
	RunID          string            `json:"runId"`
	Messages       []aguiMessage     `json:"messages"`
	ForwardedProps json.RawMessage   `json:"forwardedProps"`
	Resume         []aguiResumeEntry `json:"resume"`
}

// aguiResumeEntry answers one interrupt. The interrupt ID is a task ID.
type aguiResumeEntry struct {
	InterruptID string          `json:"interruptId"`
	Status      string          `json:"status"`
	Payload     json.RawMessage `json:"payload"`
}

type aguiMessage struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// aguiForwardedProps is how a client picks the intent and sends a structured
// input message. A chat client sends neither. An A2UI client sends the action
// a user took on a surface in A2UIAction.
type aguiForwardedProps struct {
	Intent     string          `json:"intent"`
	Input      json.RawMessage `json:"input"`
	A2UIAction *struct {
		UserAction *aguiA2UIUserAction `json:"userAction"`
	} `json:"a2uiAction"`
}

// aguiA2UIUserAction is an action a user took on an A2UI surface. The surface
// ID is a task ID, and the context is the task output.
type aguiA2UIUserAction struct {
	Name      string          `json:"name"`
	SurfaceID string          `json:"surfaceId"`
	Context   json.RawMessage `json:"context"`
}

// aguiRunError is a problem with a run's input. The client sees it as a
// RUN_ERROR event.
type aguiRunError struct {
	code    string
	message string
}

func (e *aguiRunError) Error() string {
	return e.code + ": " + e.message
}

// aguiResponseError is a problem the client sees as an HTTP error response
// rather than a run event, such as an invalid header.
type aguiResponseError struct {
	resp response
}

func (e *aguiResponseError) Error() string {
	return "error response"
}

type aguiRun struct {
	convo     *runtime.Conversation
	requestID conversation.RequestID

	// after is the output the run's stream starts after: the answered task,
	// when the run answers one.
	after optional.Optional[conversation.RequestOutputID]

	// surfaceEvents are sent at the start of the run, before its stream: they
	// update the surfaces of the tasks the run answers or cancels.
	surfaceEvents []aguiEvent
}

type aguiEvent map[string]any

func (a *AGUIAPI) handleRun(w http.ResponseWriter, r *http.Request) {
	// Read the whole body, because the server notices a client disconnect
	// only after the body is read to the end. A run is cancelled on disconnect.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes))
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error reading run input", slog.Any("error", err))
		bodyReadProblem(err, maxJSONBodyBytes, "error reading run input").WriteResponse(w)
		return
	}
	var input aguiRunInput
	if err := json.Unmarshal(body, &input); err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error decoding run input", slog.Any("error", err))
		parameterErrorResponse{"requestBody", "invalid run input"}.WriteResponse(w)
		return
	}
	target, resp := pathTargetOf(r)
	if resp != nil {
		resp.WriteResponse(w)
		return
	}
	// The thread ID is the conversation's external ID.
	if problem := externalIDProblem(input.ThreadID); problem != "" {
		parameterErrorResponse{"threadId", "threadId " + problem}.WriteResponse(w)
		return
	}
	if input.RunID == "" {
		parameterErrorResponse{"runId", "runId is required"}.WriteResponse(w)
		return
	}

	// The conversation and request headers of the REST API apply here too,
	// except the external ID, which is the thread ID.
	settings, requestTags, resp := settingsFromHeaders(r)
	if resp != nil {
		resp.WriteResponse(w)
		return
	}
	if settings.ExternalID.HasValue() {
		parameterErrorResponse{headerConversationExternalID, "the thread ID is the external ID of the conversation"}.WriteResponse(w)
		return
	}

	run, err := a.startRun(r, target, &input, settings, requestTags)
	if respErr, ok := errors.AsT[*aguiResponseError](err); ok {
		respErr.resp.WriteResponse(w)
		return
	}
	runErr, isRunErr := errors.AsT[*aguiRunError](err)
	if err != nil && !isRunErr {
		log.LogAttrs(r.Context(), slog.LevelError, "error starting run", slog.Any("error", err))
		errorResponse{err}.WriteResponse(w)
		return
	}

	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	ew := newSSEEventWriter(r.Context(), w, rc)
	defer ew.Close()

	write := func(event aguiEvent) bool {
		if err := ew.WriteEvent("", "", event); err != nil {
			// Debug because this is likely a client disconnect.
			log.LogAttrs(r.Context(), slog.LevelDebug, "error writing event", slog.Any("error", err))
			return false
		}
		ew.Flush()
		return true
	}

	if !write(aguiEvent{"type": "RUN_STARTED", "threadId": input.ThreadID, "runId": input.RunID}) {
		// A run that failed to start has no request to cancel.
		if !isRunErr {
			a.cancelAbandonedRun(r.Context(), run)
		}
		return
	}
	if isRunErr {
		write(aguiEvent{"type": "RUN_ERROR", "code": runErr.code, "message": runErr.message})
		return
	}
	for _, event := range run.surfaceEvents {
		if !write(event) {
			a.cancelAbandonedRun(r.Context(), run)
			return
		}
	}

	streamOpts := []conversation.GetRequestOutputsOption{runtime.LoadInNewTx(a.db)}
	if run.after.HasValue() {
		streamOpts = append(streamOpts, conversation.GetRequestOutputsOptionAfter{After: run.after.Value()})
	}
	for output, err := range run.convo.GetRequestOutputs(r.Context(), run.requestID, streamOpts...) {
		if err != nil {
			if r.Context().Err() == nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error reading request outputs", slog.Any("error", err))
				write(aguiEvent{"type": "RUN_ERROR", "code": "stream_error", "message": "error reading the run's output"})
				return
			}
			break
		}
		events, ended := aguiOutputEvents(input.ThreadID, input.RunID, output)
		for _, event := range events {
			if !write(event) {
				a.cancelAbandonedRun(r.Context(), run)
				return
			}
		}
		if ended {
			return
		}
	}
	a.cancelAbandonedRun(r.Context(), run)
}

// startRun reads and checks what a run needs in a read-only transaction, then
// makes its writes in a write transaction, as handleCreated does for REST.
func (a *AGUIAPI) startRun(r *http.Request, target pathTarget, input *aguiRunInput, settings *newConversationSettings, requestTags []*conversation.Tag) (*aguiRun, error) {
	ctx := r.Context()
	var props aguiForwardedProps
	if len(input.ForwardedProps) > 0 && input.ForwardedProps[0] == '{' {
		if err := json.Unmarshal(input.ForwardedProps, &props); err != nil {
			return nil, &aguiRunError{"invalid_input", "forwardedProps is not valid: " + err.Error()}
		}
	}
	readOnly := &tx.Opts{ReadOnly: true}

	// A run that answers a task continues the task's request, and its messages
	// are not read.
	action := props.A2UIAction
	if len(input.Resume) > 0 || (action != nil && action.UserAction != nil) {
		thread, err := tx.DoTx(ctx, a.db, readOnly, func(ctx context.Context) (*aguiThread, error) {
			return a.existingThreadConversation(ctx, target, input.ThreadID)
		})
		if err != nil {
			return nil, err
		}
		return tx.DoTx(ctx, a.db, nil, func(ctx context.Context) (*aguiRun, error) {
			if len(input.Resume) > 0 {
				return answerInterrupts(ctx, thread, input)
			}
			return answerA2UIAction(ctx, thread, action.UserAction)
		})
	}

	toSend, err := tx.DoTx(ctx, a.db, readOnly, func(ctx context.Context) (*aguiMessageToSend, error) {
		return a.checkMessage(r.WithContext(ctx), target, input, &props, settings, requestTags)
	})
	if err != nil {
		return nil, err
	}
	return tx.DoTx(ctx, a.db, nil, func(ctx context.Context) (*aguiRun, error) {
		return a.sendMessage(ctx, toSend)
	})
}

// aguiMessageToSend is what a run that sends a message reads and checks
// before it writes.
type aguiMessageToSend struct {
	// convo is the thread's conversation, or nil when the run creates it on
	// the mesh version of graph, with convoOptions.
	convo        *runtime.Conversation
	graph        *meshgraph.Graph
	convoOptions []runtime.ConversationOption
	// boundaryTarget and boundaryConversation are what the request is
	// checked against.
	boundaryTarget       boundaryTarget
	boundaryConversation boundary.Conversation

	mesh        *mesh.Mesh
	intentName  string
	message     serializable.VMap
	requestTags []*conversation.Tag
}

// checkMessage reads the thread's conversation and mesh, and checks the
// conversation, when the run creates it, and the request against the
// boundaries.
func (a *AGUIAPI) checkMessage(r *http.Request, target pathTarget, input *aguiRunInput, props *aguiForwardedProps, settings *newConversationSettings, requestTags []*conversation.Tag) (*aguiMessageToSend, error) {
	ctx := r.Context()
	toSend, err := a.checkThread(r, target, input.ThreadID, settings)
	if err != nil {
		return nil, err
	}

	intentName := props.Intent
	if urlIntent := r.PathValue("intent_name"); urlIntent != "" {
		if intentName != "" && intentName != urlIntent {
			return nil, &aguiRunError{"intent_conflict", fmt.Sprintf("the URL binds this run to intent %q", urlIntent)}
		}
		intentName = urlIntent
	}
	intent, err := aguiIntent(toSend.mesh.Intents(), intentName)
	if err != nil {
		return nil, err
	}
	toSend.intentName = intent.Name
	caller := boundary.CallerFromContext(r.Context())
	decision, err := a.boundaries.decide(ctx, decisionRecorderFromContext(r.Context()), toSend.boundaryTarget, caller,
		func(mesh boundary.Mesh, route *boundary.Route, caller boundary.CallerAttributes, boundaries []*boundary.Boundary) *boundary.Decision {
			return boundary.CheckRequestCreate(ctx, boundaries, caller, mesh, route, toSend.boundaryConversation, intent.Name, boundary.NewRequest(requestTags))
		})
	if err != nil {
		return nil, err
	}
	if decision.Refused() {
		return nil, &aguiRunError{"boundary_denied", refusalText(decision, caller)}
	}
	toSend.requestTags = decidedRequestTags(decision, requestTags)
	toSend.message, err = aguiInputMessage(intent, props.Input, input.Messages)
	if err != nil {
		return nil, err
	}
	return toSend, nil
}

// sendMessage adds the request of a run that checkMessage checked, creating
// the thread's conversation first if it has none.
func (a *AGUIAPI) sendMessage(ctx context.Context, toSend *aguiMessageToSend) (*aguiRun, error) {
	convo := toSend.convo
	if convo == nil {
		var err error
		convo, err = a.convoStore.NewConversation(ctx, toSend.graph.MeshID, toSend.graph.VersionID, toSend.convoOptions...)
		if err != nil {
			return nil, err
		}
		trace.Start(trace.ForConversation(ctx, convo), convo.ID(), toSend.graph.BuildSnapshot())
	}

	// A new message means the user moved on, so the thread's active request
	// is cancelled, together with any task it waits on.
	surfaceEvents, err := cancelActiveRequests(ctx, convo)
	if err != nil {
		return nil, err
	}

	// The intent's type says where a reference can be, so the message is
	// checked before its references are.
	m := toSend.mesh
	message, err := m.CheckInput(toSend.intentName, toSend.message)
	if err != nil {
		return nil, aguiRequestError(err)
	}
	invalidRefs, err := invalidInputReferences(ctx, convo, message)
	if err != nil {
		return nil, err
	}
	if len(invalidRefs) > 0 {
		return nil, &aguiRunError{"invalid_input", "input message contains invalid references"}
	}

	requestID, err := m.Request(ctx, convo, toSend.intentName, message, conversation.WithRequestTags(toSend.requestTags))
	if err != nil {
		return nil, aguiRequestError(err)
	}
	return &aguiRun{convo: convo, requestID: requestID, surfaceEvents: surfaceEvents}, nil
}

// aguiRequestError is the error a run fails with when its request cannot
// start. An input the mesh refuses fails as invalid input.
func aguiRequestError(err error) error {
	if ce, ok := errors.AsT[errors.CategorizedError](err); ok && ce.ErrorCategory() == errors.ErrorCategoryValidation {
		msg := "input message is invalid"
		if me, ok := errors.AsT[errors.ErrorWithMessage](err); ok {
			msg = me.ErrorMessage()
		}
		return &aguiRunError{"invalid_input", msg}
	}
	return err
}

// answerInterrupts completes or cancels the tasks a run's resume entries
// answer. The run continues the request of the last one.
func answerInterrupts(ctx context.Context, thread *aguiThread, input *aguiRunInput) (*aguiRun, error) {
	var run *aguiRun
	var surfaceEvents []aguiEvent
	var err error
	for _, entry := range input.Resume {
		switch entry.Status {
		case "resolved":
			output, err := aguiTaskOutput(entry.Payload)
			if err != nil {
				return nil, err
			}
			run, err = answerTask(ctx, thread.mesh, thread.convo, entry.InterruptID, output)
			if err != nil {
				return nil, err
			}
		case "cancelled":
			run, err = answerTask(ctx, thread.mesh, thread.convo, entry.InterruptID, nil)
			if err != nil {
				return nil, err
			}
		default:
			return nil, &aguiRunError{"invalid_input", fmt.Sprintf("resume status %q is not resolved or cancelled", entry.Status)}
		}
		surfaceEvents = append(surfaceEvents, run.surfaceEvents...)
	}
	if run != nil {
		run.surfaceEvents = surfaceEvents
	}
	return run, nil
}

// answerA2UIAction completes the task whose A2UI surface the user acted on.
// Every action completes the task, with its context as the output.
func answerA2UIAction(ctx context.Context, thread *aguiThread, action *aguiA2UIUserAction) (*aguiRun, error) {
	output, err := aguiTaskOutput(action.Context)
	if err != nil {
		return nil, err
	}
	if output == nil {
		output = serializable.NewMap()
	}
	return answerTask(ctx, thread.mesh, thread.convo, action.SurfaceID, output)
}

// answerTask completes an open task of a conversation with an output, or
// cancels it when the output is nil. The run continues the task's request
// just after the task, and first updates the task's surface, if it has one.
func answerTask(ctx context.Context, m *mesh.Mesh, convo *runtime.Conversation, taskIDStr string, output serializable.Value) (*aguiRun, error) {
	notOpen := &aguiRunError{"task_not_open", fmt.Sprintf("task %q is not open", taskIDStr)}
	taskID, err := common.ParseID[conversation.RequestOutput](taskIDStr)
	if err != nil {
		return nil, notOpen
	}
	requestID, err := taskRequest(ctx, convo, taskID)
	if err != nil {
		return nil, err
	}
	if requestID == "" {
		return nil, notOpen
	}
	task, err := openTask(ctx, convo, requestID, taskID)
	if err != nil {
		if ce, ok := errors.AsT[errors.CategorizedError](err); ok && (ce.ErrorCategory() == errors.ErrorCategoryNotFound || ce.ErrorCategory() == errors.ErrorCategoryConflict) {
			return nil, notOpen
		}
		return nil, err
	}

	if output == nil {
		err = cancelTask(ctx, m, convo, requestID, task)
	} else {
		err = completeTask(ctx, m, convo, requestID, task, output)
	}
	if err != nil {
		if ce, ok := errors.AsT[errors.CategorizedError](err); ok && ce.ErrorCategory() == errors.ErrorCategoryValidation {
			return nil, &aguiRunError{"invalid_task_output", "the answer does not match the task's output schema: " + err.Error()}
		}
		return nil, err
	}
	run := &aguiRun{convo: convo, requestID: requestID, after: optional.Of(task.ID)}
	if operations, ok := aguiA2UIAnsweredOperations(task, output); ok {
		run.surfaceEvents = []aguiEvent{aguiSurfaceSnapshot(task, operations)}
	}
	return run, nil
}

// aguiTaskOutput reads a task output a client sent. Nothing sent reads as nil.
func aguiTaskOutput(raw json.RawMessage) (serializable.Value, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	v, err := serializable.ReadRawJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, &aguiRunError{"invalid_task_output", "the answer is not valid JSON"}
	}
	return v, nil
}

// taskRequest returns the active request of a conversation that holds a task,
// or "" when none does.
func taskRequest(ctx context.Context, convo *runtime.Conversation, taskID conversation.RequestOutputID) (conversation.RequestID, error) {
	active, err := convo.ActiveRequestIDs(ctx)
	if err != nil {
		return "", err
	}
	for _, requestID := range active {
		_, err := convo.GetRequestOutput(ctx, requestID, taskID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return "", err
		}
		return requestID, nil
	}
	return "", nil
}

// cancelActiveRequests cancels the active requests of a conversation. It
// returns the events that delete the surface of the task each request waits
// on, so the client does not leave a form open that can no longer complete.
func cancelActiveRequests(ctx context.Context, convo *runtime.Conversation) ([]aguiEvent, error) {
	active, err := convo.ActiveRequestIDs(ctx)
	if err != nil {
		return nil, err
	}
	var events []aguiEvent
	for _, requestID := range active {
		task, ok, err := shownOpenTask(ctx, convo, requestID)
		if err != nil {
			return nil, err
		}
		if ok {
			if operations, ok := aguiA2UIAnsweredOperations(task, nil); ok {
				events = append(events, aguiSurfaceSnapshot(task, operations))
			}
		}
		if err := convo.CancelRequest(ctx, requestID); err != nil {
			return nil, err
		}
	}
	return events, nil
}

// shownOpenTask returns the open task of a request that the client was shown.
// A run ends on the first task it reaches, so that is the request's first
// task with no response; the request's later open tasks were never sent.
func shownOpenTask(ctx context.Context, convo *runtime.Conversation, requestID conversation.RequestID) (conversation.RequestOutput, bool, error) {
	var tasks []conversation.RequestOutput
	answered := map[common.EntityID[conversation.RequestOutput]]bool{}
	for output, err := range convo.GetRequestOutputs(ctx, requestID, conversation.GetRequestOutputsOptionNonBlocking{}) {
		if err != nil {
			return conversation.RequestOutput{}, false, err
		}
		switch output.OutputType {
		case conversation.RequestOutputTypeTask:
			tasks = append(tasks, output)
		case conversation.RequestOutputTypeTaskResponse:
			if output.InReplyTo.HasValue() {
				answered[output.InReplyTo.Value()] = true
			}
		}
	}
	for _, task := range tasks {
		if !answered[task.ID] {
			return task, true, nil
		}
	}
	return conversation.RequestOutput{}, false, nil
}

// aguiThread is a thread's conversation and its mesh version.
type aguiThread struct {
	convo *runtime.Conversation
	mesh  *mesh.Mesh
}

// existingThreadConversation reads the conversation of a thread that has one
// on the target's mesh, and its mesh version. A run that answers a task needs
// one.
func (a *AGUIAPI) existingThreadConversation(ctx context.Context, target pathTarget, threadID string) (*aguiThread, error) {
	noTask := &aguiRunError{"task_not_open", "this thread has no open task"}
	convo, err := a.convoStore.GetByExternalID(ctx, threadID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, noTask
	}
	if err != nil {
		return nil, err
	}
	meshID, err := a.targetMeshID(ctx, target)
	if err != nil {
		return nil, err
	}
	if convo.MeshID != meshID {
		return nil, noTask
	}
	m, err := buildMeshVersion(ctx, a.meshProvider, convo.MeshVersionID)
	if err != nil {
		return nil, err
	}
	return &aguiThread{convo: convo, mesh: m}, nil
}

// checkThread reads the conversation whose external ID is the thread ID, and
// its mesh version. For the first run of a thread, it reads the target's mesh
// and checks creating the conversation, with the conversation options,
// against the boundaries. Later runs keep the thread's mesh version and ignore
// the options, as the REST API does, but must name a target on the same mesh.
func (a *AGUIAPI) checkThread(r *http.Request, target pathTarget, threadID string, settings *newConversationSettings) (*aguiMessageToSend, error) {
	ctx := r.Context()
	found, err := a.convoStore.GetByExternalID(ctx, threadID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		meshID, err := a.targetMeshID(ctx, target)
		if err != nil {
			return nil, err
		}
		if found.MeshID != meshID {
			return nil, &aguiRunError{"thread_conflict", "this thread belongs to a different mesh"}
		}
		m, err := buildMeshVersion(ctx, a.meshProvider, found.MeshVersionID)
		if err != nil {
			return nil, err
		}
		return &aguiMessageToSend{convo: found, mesh: m, boundaryTarget: conversationTarget(found), boundaryConversation: found.BoundaryConversation()}, nil
	}

	graph, err := a.meshProvider.GetMesh(ctx, target.meshID, target.ordinal, target.label, target.routeID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &aguiRunError{"mesh_not_found", "mesh version or route not found"}
	}
	if err != nil {
		return nil, err
	}
	m, err := a.meshProvider.BuildMesh(graph)
	if err != nil {
		return nil, err
	}
	convoOptions, resp := settings.options(ctx, a.channelQueries, headerNotificationChannel)
	if resp != nil {
		return nil, &aguiResponseError{resp}
	}
	convoOptions = append(convoOptions, runtime.WithExternalID(threadID))
	caller := boundary.CallerFromContext(r.Context())
	boundaryTarget := boundaryTarget{meshVersionID: string(graph.VersionID), accessPointID: caller.AccessPointID}
	if target.routeID.HasValue() {
		boundaryTarget.routeID = string(target.routeID.Value())
		convoOptions = append(convoOptions, runtime.WithRoute(boundaryTarget.routeID))
	}
	newConversation := newConversationAttributes(settings)
	newConversation.ExternalID = threadID
	decision, err := a.boundaries.decide(ctx, decisionRecorderFromContext(r.Context()), boundaryTarget, caller,
		func(mesh boundary.Mesh, route *boundary.Route, caller boundary.CallerAttributes, boundaries []*boundary.Boundary) *boundary.Decision {
			return boundary.CheckConversationCreate(ctx, boundaries, caller, mesh, route, newConversation)
		})
	if err != nil {
		return nil, err
	}
	if decision.Refused() {
		return nil, &aguiRunError{"boundary_denied", refusalText(decision, caller)}
	}
	return &aguiMessageToSend{
		convoOptions:         append(convoOptions, decidedConversationOptions(decision, settings.Tags)...),
		boundaryTarget:       boundaryTarget,
		boundaryConversation: applyBoundary(newConversation, decision),
		graph:                graph,
		mesh:                 m,
	}, nil
}

// targetMeshID returns the mesh of a run's target, looking up a route's.
func (a *AGUIAPI) targetMeshID(ctx context.Context, target pathTarget) (mesh.ID, error) {
	if target.meshID.HasValue() {
		return target.meshID.Value(), nil
	}
	meshID, _, err := a.meshProvider.ResolveMeshVersion(ctx, target.meshID, target.ordinal, target.label, target.routeID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", &aguiRunError{"mesh_not_found", "route not found"}
	}
	return meshID, err
}

// cancelAbandonedRun cancels the request of a run whose client disconnected. AG-UI
// clients stop a run by closing the connection, and none reconnect to it.
func (a *AGUIAPI) cancelAbandonedRun(ctx context.Context, run *aguiRun) {
	ctx = context.WithoutCancel(ctx)
	_, err := tx.DoTx(ctx, a.db, &tx.Opts{}, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, run.convo.CancelRequest(ctx, run.requestID)
	})
	if err != nil {
		log.LogAttrs(ctx, slog.LevelInfo, "error cancelling abandoned run", slog.Any("error", err))
	}
}

// aguiIntent picks the intent a run calls: the one the client names, in
// forwardedProps or in the URL, or the mesh's only intent.
func aguiIntent(intents []*mesh.IntentDescription, name string) (*mesh.IntentDescription, error) {
	if name != "" {
		for _, intent := range intents {
			if intent.Name == name {
				return intent, nil
			}
		}
		return nil, &aguiRunError{"intent_not_found", fmt.Sprintf("intent %q not found", name)}
	}
	if len(intents) == 1 {
		return intents[0], nil
	}
	names := make([]string, 0, len(intents))
	for _, intent := range intents {
		names = append(names, intent.Name)
	}
	return nil, &aguiRunError{"intent_required", "this mesh has several intents, so the URL or forwardedProps.intent must name one of: " + strings.Join(names, ", ")}
}

// aguiInputMessage builds the intent's input message. A structured input in
// forwardedProps is used as it is. Otherwise the text of the last user message
// fills the intent's text property.
func aguiInputMessage(intent *mesh.IntentDescription, structuredInput json.RawMessage, messages []aguiMessage) (serializable.VMap, error) {
	if len(structuredInput) > 0 && string(structuredInput) != "null" {
		v, err := serializable.ReadRawJSON(bytes.NewReader(structuredInput))
		if err != nil {
			return nil, &aguiRunError{"invalid_input", "forwardedProps.input is not valid JSON"}
		}
		m, ok := v.(serializable.VMap)
		if !ok {
			return nil, &aguiRunError{"invalid_input", "forwardedProps.input must be an object"}
		}
		return m, nil
	}

	property, ok := aguiTextProperty(intent.InputMessageType)
	if !ok {
		return nil, &aguiRunError{"input_required", fmt.Sprintf("intent %q takes a structured input, so forwardedProps.input is required", intent.Name)}
	}
	text, ok := aguiLastUserText(messages)
	if !ok {
		return nil, &aguiRunError{"input_required", "the last message must be a user message with text"}
	}
	return serializable.NewMap(serializable.ObjectProperty{Key: property, Value: serializable.VString(text)}), nil
}

// aguiTextProperty returns the property a chat message fills: the input's
// only required property, when it is a string.
func aguiTextProperty(t *serializable.TMap) (string, bool) {
	if t == nil {
		return "", false
	}
	var found *serializable.TProperty
	for i := range t.Properties {
		if t.Properties[i].Required {
			if found != nil {
				return "", false
			}
			found = &t.Properties[i]
		}
	}
	if found == nil {
		return "", false
	}
	if _, ok := found.Type.(*serializable.TString); !ok {
		return "", false
	}
	return found.Name, true
}

// aguiLastUserText returns the text of the last message, when a user sent it.
// Content is a string or a list of parts, and only text parts count.
func aguiLastUserText(messages []aguiMessage) (string, bool) {
	if len(messages) == 0 {
		return "", false
	}
	last := messages[len(messages)-1]
	if last.Role != "user" {
		return "", false
	}

	var text string
	if err := json.Unmarshal(last.Content, &text); err == nil {
		return text, text != ""
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(last.Content, &parts); err != nil {
		return "", false
	}
	var texts []string
	for _, part := range parts {
		if part.Type == "text" && part.Text != "" {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n"), len(texts) > 0
}

// aguiOutputEvents returns the AG-UI events for one request output, and
// whether the output ends the run.
func aguiOutputEvents(threadID, runID string, output conversation.RequestOutput) ([]aguiEvent, bool) {
	id := output.ID.ExternalRepresentation()
	switch output.OutputType {
	case conversation.RequestOutputTypeMessage:
		return aguiTextMessage(id, aguiText(output.Data)), false
	case conversation.RequestOutputTypeThinking:
		text := aguiText(output.Data)
		if text == "" {
			return nil, false
		}
		spanID := id + "-reasoning"
		return []aguiEvent{
			{"type": "REASONING_START", "messageId": spanID},
			{"type": "REASONING_MESSAGE_START", "messageId": id, "role": "reasoning"},
			{"type": "REASONING_MESSAGE_CONTENT", "messageId": id, "delta": text},
			{"type": "REASONING_MESSAGE_END", "messageId": id},
			{"type": "REASONING_END", "messageId": spanID},
		}, false
	case conversation.RequestOutputTypeResponse:
		events := aguiTextMessage(id, aguiResponseText(output.Data))
		data := serializable.JsonMarshaller{Value: output.Data}
		events = append(events,
			aguiEvent{"type": "STATE_SNAPSHOT", "snapshot": map[string]any{"response": data}},
			aguiEvent{"type": "RUN_FINISHED", "threadId": threadID, "runId": runID, "result": data},
		)
		return events, true
	case conversation.RequestOutputTypeError:
		return []aguiEvent{{"type": "RUN_ERROR", "code": "mesh_error", "message": aguiText(output.Data)}}, true
	case conversation.RequestOutputTypeCancelled:
		return []aguiEvent{{"type": "RUN_FINISHED", "threadId": threadID, "runId": runID, "outcome": map[string]any{"type": "cancelled"}}}, true
	case conversation.RequestOutputTypeTask:
		return aguiTaskEvents(threadID, runID, output), true
	}
	return nil, false
}

// aguiTaskEvents ends a run on a task. A task with an a2ui
// presentation shows as an A2UI surface, and any other task as an interrupt.
// The surface ID and the interrupt ID are the task ID.
func aguiTaskEvents(threadID, runID string, task conversation.RequestOutput) []aguiEvent {
	id := task.ID.ExternalRepresentation()
	if operations, ok := aguiA2UIOperations(task); ok {
		return []aguiEvent{
			aguiSurfaceSnapshot(task, operations),
			{"type": "RUN_FINISHED", "threadId": threadID, "runId": runID},
		}
	}

	data := conversation.ReadTaskData(task.Data)
	interrupt := map[string]any{"id": id, "reason": data.Kind}
	if name, ok := serializable.GetMapValue[string](data.Details, "name"); ok && data.Kind == conversation.TaskKindClientTask {
		interrupt["reason"] = name
	}
	if data.ResponseSchema != nil {
		interrupt["responseSchema"] = serializable.JsonMarshaller{Value: data.ResponseSchema}
	}
	metadata := map[string]any{"kind": data.Kind, data.Kind: serializable.JsonMarshaller{Value: data.Details}}
	interrupt["metadata"] = metadata
	return []aguiEvent{{"type": "RUN_FINISHED", "threadId": threadID, "runId": runID,
		"outcome": map[string]any{"type": "interrupt", "interrupts": []any{interrupt}}}}
}

// aguiA2UIOperations returns the A2UI v0.9 messages that show the open
// surface of a task's a2ui presentation, with the task input as the
// data model. It reports false when the task has no a2ui presentation.
func aguiA2UIOperations(task conversation.RequestOutput) ([]any, bool) {
	form, ok := aguiA2UIForm(task)
	if !ok {
		return nil, false
	}
	var input serializable.Value = serializable.NewMap()
	if v, ok := conversation.ReadTaskData(task.Data).Details.Get("input"); ok && v != nil {
		input = v
	}
	return aguiA2UISurfaceOperations(task, form, "open", input)
}

// aguiA2UIAnsweredOperations returns the A2UI v0.9 messages that show a task's
// surface once the task is answered: its completed surface, with the output as
// the data model, or the deletion of the surface when output is nil because
// the task was cancelled, or when the form has no completed surface. It
// reports false when the task has no a2ui presentation.
func aguiA2UIAnsweredOperations(task conversation.RequestOutput, output serializable.Value) ([]any, bool) {
	form, ok := aguiA2UIForm(task)
	if !ok {
		return nil, false
	}
	if output != nil {
		if operations, ok := aguiA2UISurfaceOperations(task, form, "completed", output); ok {
			return operations, true
		}
	}
	return []any{map[string]any{"version": "v0.9", "deleteSurface": map[string]any{
		"surfaceId": task.ID.ExternalRepresentation()}}}, true
}

// aguiSurfaceSnapshot is the event that replaces a task's surface with the
// result of A2UI operations.
func aguiSurfaceSnapshot(task conversation.RequestOutput, operations []any) aguiEvent {
	return aguiEvent{"type": "ACTIVITY_SNAPSHOT", "messageId": task.ID.ExternalRepresentation(),
		"activityType": "a2ui-surface", "replace": true, "content": map[string]any{"a2ui_operations": operations}}
}

// aguiA2UIForm returns the content of a task's a2ui presentation.
func aguiA2UIForm(task conversation.RequestOutput) (serializable.VMap, bool) {
	data := conversation.ReadTaskData(task.Data)
	if data.Kind != conversation.TaskKindClientTask {
		return nil, false
	}
	presentations, ok := data.Details.Get("presentations")
	if !ok {
		return nil, false
	}
	list, ok := presentations.(serializable.VList)
	if !ok {
		return nil, false
	}
	var err error
	for _, item := range list.Items(&err) {
		presentation, ok := item.(serializable.VMap)
		if !ok {
			continue
		}
		if t, _ := presentation.Get("type"); t == serializable.VString("a2ui") {
			content, _ := presentation.Get("content")
			form, ok := content.(serializable.VMap)
			return form, ok && err == nil
		}
	}
	return nil, false
}

// aguiA2UISurfaceOperations returns the A2UI v0.9 messages that show one
// surface of an a2ui form, with the surface ID of the task. It reports false
// when the form has no such surface.
func aguiA2UISurfaceOperations(task conversation.RequestOutput, form serializable.VMap, state string, dataModel serializable.Value) ([]any, bool) {
	surface, _ := form.Get(state)
	surfaceMap, ok := surface.(serializable.VMap)
	if !ok {
		return nil, false
	}
	catalogID, _ := form.Get("catalogId")
	components, _ := surfaceMap.Get("components")

	id := task.ID.ExternalRepresentation()
	return []any{
		map[string]any{"version": "v0.9", "createSurface": map[string]any{
			"surfaceId": id, "catalogId": serializable.JsonMarshaller{Value: catalogID}}},
		map[string]any{"version": "v0.9", "updateComponents": map[string]any{
			"surfaceId": id, "components": serializable.JsonMarshaller{Value: components}}},
		map[string]any{"version": "v0.9", "updateDataModel": map[string]any{
			"surfaceId": id, "path": "/", "value": serializable.JsonMarshaller{Value: dataModel}}},
	}, true
}

func aguiTextMessage(id, text string) []aguiEvent {
	if text == "" {
		return nil
	}
	return []aguiEvent{
		{"type": "TEXT_MESSAGE_START", "messageId": id, "role": "assistant"},
		{"type": "TEXT_MESSAGE_CONTENT", "messageId": id, "delta": text},
		{"type": "TEXT_MESSAGE_END", "messageId": id},
	}
}

// aguiText returns a string value as it is, and any other value as JSON.
func aguiText(v serializable.Value) string {
	if s, ok := v.(serializable.VString); ok {
		return string(s)
	}
	b, err := serializable.AppendRawJSON(nil, v)
	if err != nil {
		return ""
	}
	return string(b)
}

// aguiResponseText is the chat text of a final response. A response with one
// string property shows as that text, and any other as a JSON block.
func aguiResponseText(v serializable.Value) string {
	if s, ok := aguiOnlyString(v); ok {
		return s
	}
	return "```json\n" + aguiText(v) + "\n```"
}

// aguiOnlyString returns the value of a map's only property, when it is a
// string.
func aguiOnlyString(v serializable.Value) (string, bool) {
	m, ok := v.(serializable.VMap)
	if !ok {
		return "", false
	}
	var only serializable.Value
	count := 0
	for _, value := range m.Items() {
		only = value
		count++
	}
	s, ok := only.(serializable.VString)
	return string(s), ok && count == 1
}
