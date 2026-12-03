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
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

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

// mcpTasksExtension is the MCP Tasks extension
// (https://modelcontextprotocol.io/extensions/tasks/overview).
const mcpTasksExtension = "io.modelcontextprotocol/tasks"

// mcpInputRequestsVersion is the first MCP version where a tool call can
// return input requests for the client to answer in a retry.
const mcpInputRequestsVersion = "2026-07-28"

// Partite's extension to elicitation. A mesh task's output schema may not fit
// an elicitation form, so the elicitation's _meta also holds the full schema
// and the task's presentations, for a client that can show more than a form.
const (
	mcpElicitationExtension = "ai.partite/elicitation"
	mcpMetaOutputSchema     = "ai.partite/outputSchema"
	mcpMetaPresentations    = "ai.partite/presentations"
)

// mcpTaskPollInterval is how often a client is told to poll a task.
const mcpTaskPollInterval = time.Second

// MCPAPI serves a mesh as an MCP server. Each intent is a tool, and each tool
// call is a request in a new conversation, or in the conversation with the
// external ID the client names. The server keeps no state between HTTP
// requests: a mesh task the request waits on is an elicitation, and a client
// that supports the Tasks extension gets a task it polls.
type MCPAPI struct {
	db             *tx.DB
	meshProvider   MeshProvider
	convoStore     *runtime.ConversationStore
	channelQueries convdb.NotificationChannelQueries
	boundaries     boundaryChecker
	router         http.Handler
}

func NewMCPAPI(db *tx.DB, meshProvider MeshProvider, convoStore *runtime.ConversationStore, boundaries BoundarySource, decisions DecisionRecorder) *MCPAPI {
	mux := http.NewServeMux()
	a := &MCPAPI{
		db:             db,
		meshProvider:   meshProvider,
		convoStore:     convoStore,
		channelQueries: convdb.NewNotificationChannelQueries(db),
		boundaries:     boundaryChecker{source: boundaries},
		router:         recordDecisions(decisions, mux),
	}
	for _, target := range pathTargets {
		mux.HandleFunc("/mcp"+target, a.serve)
	}
	return a
}

func (a *MCPAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.router.ServeHTTP(w, r)
}

// serve resolves the mesh version the path names and the conversation
// options, and hands the HTTP request to an MCP server for that mesh version.
func (a *MCPAPI) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && !refuseBatch(w, r) {
		return
	}
	target, resp := pathTargetOf(r)
	if resp != nil {
		resp.WriteResponse(w)
		return
	}
	settings, requestTags, resp := settingsFromHeaders(r)
	if resp != nil {
		resp.WriteResponse(w)
		return
	}
	res, err := tx.DoTx(r.Context(), a.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (mcpResolved, error) {
		if !mcpMethodNeedsTools(r) {
			return a.resolveWithoutTools(ctx, target, settings)
		}
		graph, err := a.meshProvider.GetMesh(ctx, target.meshID, target.ordinal, target.label, target.routeID)
		if errors.Is(err, sql.ErrNoRows) {
			return mcpResolved{resp: notFoundResponse{"mesh version or route not found"}}, nil
		}
		if err != nil {
			return mcpResolved{}, err
		}
		resolvedMeshID, meshVersionID := graph.MeshID, graph.VersionID
		caller := boundary.CallerFromContext(r.Context())
		boundaryTarget := boundaryTarget{meshVersionID: string(meshVersionID), accessPointID: caller.AccessPointID}
		if target.routeID.HasValue() {
			boundaryTarget.routeID = string(target.routeID.Value())
		}
		decisions := decisionRecorderFromContext(r.Context())
		boundaryConversation := newConversationAttributes(settings)
		existing := false

		// The tools of an existing conversation are those of its mesh version.
		if settings.ExternalID.HasValue() {
			convo, err := a.convoStore.GetByExternalID(ctx, settings.ExternalID.Value())
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return mcpResolved{}, err
			}
			if err == nil {
				if convo.MeshID != resolvedMeshID {
					return mcpResolved{resp: errorResponse{errMCPConversationOfOtherMesh}}, nil
				}
				graph, err = a.meshProvider.GetMeshVersion(ctx, convo.MeshVersionID)
				if err != nil {
					return mcpResolved{}, err
				}
				meshVersionID = convo.MeshVersionID
				boundaryTarget = conversationTarget(convo)
				boundaryConversation = convo.BoundaryConversation()
				existing = true
			}
		}
		convoOpts, resp := settings.options(ctx, a.channelQueries, headerNotificationChannel)
		if resp != nil {
			return mcpResolved{resp: resp}, nil
		}
		if boundaryTarget.routeID != "" {
			convoOpts = append(convoOpts, runtime.WithRoute(boundaryTarget.routeID))
		}

		// A tool call makes a new conversation unless the client names an
		// existing one, so every request is checked as one that would.
		if !existing {
			decision, resp := a.boundaries.decideResponse(ctx, decisions, boundaryTarget, caller,
				func(mesh boundary.Mesh, route *boundary.Route, caller boundary.CallerAttributes, boundaries []*boundary.Boundary) *boundary.Decision {
					return boundary.CheckConversationCreate(ctx, boundaries, caller, mesh, route, boundaryConversation)
				})
			if resp != nil {
				return mcpResolved{resp: resp}, nil
			}
			convoOpts = append(convoOpts, decidedConversationOptions(decision, settings.Tags)...)
			// A tool call's new conversation gets the tags and tracing the
			// boundaries set, so tools are listed and calls checked with them.
			boundaryConversation = applyBoundary(boundaryConversation, decision)
		}
		m, err := a.meshProvider.BuildMesh(graph)
		if err != nil {
			return mcpResolved{}, err
		}
		names := make([]string, 0)
		for _, intent := range m.Intents() {
			names = append(names, intent.Name)
		}
		// A tool call's request carries the headers' tags, so the tools are
		// listed for that request.
		listed, err := a.boundaries.listedIntents(ctx, boundaryTarget, caller, boundaryConversation, boundary.NewRequest(requestTags), names)
		if err != nil {
			return mcpResolved{}, err
		}
		return mcpResolved{server: &mcpMeshServer{
			api:                  a,
			meshID:               resolvedMeshID,
			mesh:                 m,
			graph:                graph,
			meshVersionID:        meshVersionID,
			listed:               listed,
			externalID:           settings.ExternalID,
			convoOpts:            convoOpts,
			boundaryTarget:       boundaryTarget,
			boundaryConversation: boundaryConversation,
			requestTags:          requestTags,
			caller:               caller,
			decisions:            decisions,
		}}, nil
	})
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error resolving mesh", slog.Any("error", err))
		errorResponse{errors.Enhanced(err).WithUserMessage("error resolving mesh")}.WriteResponse(w)
		return
	}
	if res.resp != nil {
		res.resp.WriteResponse(w)
		return
	}

	server := res.server.newServer(r.Context())
	opts := mcpHandlerOptions
	sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &opts).ServeHTTP(w, r)
}

// mcpHandlerOptions are the options of the SDK handler that serves MCP. A tool
// call can run for minutes without a message, and a load balancer closes a
// connection that is idle for 60 seconds, so an idle response stream gets an
// SSE comment as often as the event streams in responses.go get a ping.
var mcpHandlerOptions = sdk.StreamableHTTPOptions{
	Stateless:                    true,
	PropagateRequestCancellation: true,
	StreamKeepAlive:              15 * time.Second,
}

// refuseBatch reads the body of a POST, and refuses it when it is a JSON-RPC
// batch. The SDK accepts a batch from a client of a protocol before
// 2025-06-18, which dropped them, and runs every call in it at once, so one
// POST could start tens of thousands of tool calls. It reports whether the
// request is passed on to the SDK, with its body put back.
func refuseBatch(w http.ResponseWriter, r *http.Request) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, sdk.DefaultMaxRequestBodyBytes))
	if err != nil {
		if _, tooLarge := errors.AsT[*http.MaxBytesError](err); tooLarge {
			http.Error(w, "the request body is too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "the request body could not be read", http.StatusBadRequest)
		}
		return false
	}
	if trimmed := bytes.TrimLeft(body, " \t\r\n"); len(trimmed) > 0 && trimmed[0] == '[' {
		http.Error(w, "JSON-RPC batches are not supported", http.StatusBadRequest)
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return true
}

// mcpResolved is the server for an HTTP request, or the response that refuses
// it.
type mcpResolved struct {
	server *mcpMeshServer
	resp   response
}

// mcpMethodNeedsTools reports whether the MCP method of r lists or calls tools,
// which are the only methods that need the mesh built. The method is read from
// the Mcp-Method header, which the SDK checks against the body for the
// protocol versions that require it. A request without the header is taken to
// need them.
func mcpMethodNeedsTools(r *http.Request) bool {
	switch r.Header.Get("Mcp-Method") {
	case "":
		return true
	case "tools/list", "tools/call":
		return true
	}
	return false
}

// resolveWithoutTools resolves the mesh version of a request whose method
// needs no tools, such as polling a task, without building the mesh. A
// server for it lists no tools, so no conversation can be created through it
// and no boundary is checked.
func (a *MCPAPI) resolveWithoutTools(ctx context.Context, target pathTarget, settings *newConversationSettings) (mcpResolved, error) {
	meshID, meshVersionID, err := a.meshProvider.ResolveMeshVersion(ctx, target.meshID, target.ordinal, target.label, target.routeID)
	if errors.Is(err, sql.ErrNoRows) {
		return mcpResolved{resp: notFoundResponse{"mesh version or route not found"}}, nil
	}
	if err != nil {
		return mcpResolved{}, err
	}
	if settings.ExternalID.HasValue() {
		convo, err := a.convoStore.GetByExternalID(ctx, settings.ExternalID.Value())
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return mcpResolved{}, err
		}
		if err == nil {
			if convo.MeshID != meshID {
				return mcpResolved{resp: errorResponse{errMCPConversationOfOtherMesh}}, nil
			}
			meshVersionID = convo.MeshVersionID
		}
	}
	return mcpResolved{server: &mcpMeshServer{
		api:           a,
		meshID:        meshID,
		meshVersionID: meshVersionID,
		externalID:    settings.ExternalID,
	}}, nil
}

// mcpMeshServer answers the MCP requests of one HTTP request, for the mesh
// version the HTTP request resolved.
type mcpMeshServer struct {
	api    *MCPAPI
	meshID mesh.ID
	// mesh is nil when the request's method needs no tools.
	mesh          *mesh.Mesh
	meshVersionID mesh.VersionID
	// graph is what mesh was built from. It is nil when mesh is.
	graph *meshgraph.Graph
	// listed are the intents the caller's boundaries may allow, which are
	// the tools the server lists.
	listed     []string
	externalID optional.Optional[string]
	convoOpts  []runtime.ConversationOption
	// boundaryTarget and boundaryConversation are what a tool call that
	// creates a conversation is checked against.
	boundaryTarget       boundaryTarget
	boundaryConversation boundary.Conversation
	requestTags          []*conversation.Tag
	caller               boundary.Caller
	decisions            DecisionRecorder
}

func (s *mcpMeshServer) newServer(ctx context.Context) *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: string(s.meshID), Version: string(s.meshVersionID)}, &sdk.ServerOptions{
		Capabilities: &sdk.ServerCapabilities{
			Tools: &sdk.ToolCapabilities{},
			Extensions: map[string]any{
				mcpTasksExtension:       map[string]any{},
				mcpElicitationExtension: map[string]any{},
			},
		},
	})

	var intents []*mesh.IntentDescription
	if s.mesh != nil {
		intents = s.mesh.Intents()
	}
	slices.SortFunc(intents, func(a, b *mesh.IntentDescription) int { return strings.Compare(a.Name, b.Name) })
	for _, intent := range intents {
		if !slices.Contains(s.listed, intent.Name) {
			continue
		}
		tool, err := mcpIntentTool(intent)
		if err != nil {
			log.LogAttrs(ctx, slog.LevelWarn, "intent is not an MCP tool", slog.String("intent", intent.Name), slog.Any("error", err))
			continue
		}
		server.AddTool(tool, s.handleToolCall)
	}

	server.AddReceivingMiddleware(s.createTaskMiddleware)
	// These only fail for the name of a standard method.
	_ = sdk.AddReceivingCustomMethod(server, "tasks/get", s.handleGetTask)
	_ = sdk.AddReceivingCustomMethod(server, "tasks/update", s.handleUpdateTask)
	_ = sdk.AddReceivingCustomMethod(server, "tasks/cancel", s.handleCancelTask)
	return server
}

// mcpIntentTool describes an intent as a tool. The input schema is the
// intent's input message type. The output schema is the schema of the
// intent's response, or any of them when it has several, since a response
// does not say which one it is.
func mcpIntentTool(intent *mesh.IntentDescription) (*sdk.Tool, error) {
	inputSchema := map[string]any{"type": "object"}
	if intent.InputMessageType != nil {
		var err error
		inputSchema, err = mcpSchema(intent.InputMessageType)
		if err != nil {
			return nil, err
		}
	}
	if inputSchema["type"] == nil {
		inputSchema["type"] = "object"
	}
	if inputSchema["type"] != "object" {
		return nil, fmt.Errorf("input schema type is %v, not object", inputSchema["type"])
	}

	responses := slices.Clone(intent.Responses)
	slices.SortFunc(responses, func(a, b *mesh.ResponseDescription) int { return strings.Compare(a.Name, b.Name) })
	var responseSchemas []any
	for _, response := range responses {
		if response.MessageType == nil {
			responseSchemas = nil
			break
		}
		schema, err := mcpSchema(response.MessageType)
		if err != nil {
			return nil, err
		}
		responseSchemas = append(responseSchemas, schema)
	}

	tool := &sdk.Tool{Name: intent.Name, Description: intent.Description, InputSchema: inputSchema}
	switch len(responseSchemas) {
	case 0:
	case 1:
		tool.OutputSchema = responseSchemas[0]
	default:
		tool.OutputSchema = map[string]any{"type": "object", "anyOf": responseSchemas}
	}
	return tool, nil
}

// mcpSchema returns the JSON schema of a type, as the author wrote it when
// they did.
func mcpSchema(t *serializable.TMap) (map[string]any, error) {
	b, err := json.Marshal(serializable.JsonSchemaFromType(t))
	if err != nil {
		return nil, err
	}
	var schema map[string]any
	if err := json.Unmarshal(b, &schema); err != nil {
		return nil, err
	}
	return schema, nil
}

// mcpToolRequest is the mesh request a tool call started.
type mcpToolRequest struct {
	convo     *runtime.Conversation
	requestID conversation.RequestID
}

// taskID is the ID of the request as an MCP task.
func (t mcpToolRequest) taskID() string {
	return t.convo.ID() + "." + string(t.requestID)
}

// requestState is the state of a tool call that waits on a mesh task. The
// client sends it back with its answer.
func (t mcpToolRequest) requestState(meshTaskID conversation.RequestOutputID) string {
	return t.taskID() + "." + meshTaskID.ExternalRepresentation()
}

// mcpInputError is a problem with a tool call the client sees as a tool error:
// its arguments, so a model can correct its call, or a refusal to start it for
// now.
type mcpInputError struct {
	message string
}

func (e *mcpInputError) Error() string {
	return e.message
}

func (s *mcpMeshServer) handleToolCall(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
	if req.Params.RequestState != "" {
		return s.continueToolCall(ctx, req)
	}
	toolRequest, err := s.startToolRequest(ctx, req.Params.Name, req.Params.Arguments)
	if inputErr, ok := errors.AsT[*mcpInputError](err); ok {
		return mcpErrorResult(inputErr.message), nil
	}
	if err != nil {
		return nil, err
	}
	return s.awaitToolResult(ctx, req, toolRequest, optional.Nil[conversation.RequestOutputID]())
}

// createTaskMiddleware answers a tool call with a task when the client
// supports the Tasks extension. The request runs on, and the client polls
// the task for its result.
func (s *mcpMeshServer) createTaskMiddleware(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		call, ok := req.(*sdk.CallToolRequest)
		if method != "tools/call" || !ok || call.Params.RequestState != "" || !mcpClientTakesTasks(call.Session) {
			return next(ctx, method, req)
		}
		toolRequest, err := s.startToolRequest(ctx, call.Params.Name, call.Params.Arguments)
		if inputErr, ok := errors.AsT[*mcpInputError](err); ok {
			return mcpErrorResult(inputErr.message), nil
		}
		if err != nil {
			return nil, err
		}
		now := time.Now()
		return &mcpTaskResult{ResultType: "task", mcpTask: mcpTask{
			TaskID:         toolRequest.taskID(),
			Status:         "working",
			CreatedAt:      now,
			LastUpdatedAt:  now,
			PollIntervalMs: mcpTaskPollInterval.Milliseconds(),
		}}, nil
	}
}

// errMCPConversationOfOtherMesh is the error for an external ID whose
// conversation belongs to another mesh.
var errMCPConversationOfOtherMesh = errors.Enhanced(errors.New("conversation belongs to a different mesh")).
	WithCategory(errors.ErrorCategoryConflict).WithUserMessage("this conversation belongs to a different mesh")

// startToolRequest starts the request of a tool call, in its conversation.
func (s *mcpMeshServer) startToolRequest(ctx context.Context, toolName string, arguments json.RawMessage) (mcpToolRequest, error) {
	// A server built for a method that needs no tools has no mesh and lists no
	// tools. The method came from the client's Mcp-Method header, which the SDK
	// doesn't check against an older protocol's request, so a tool call can
	// still reach this server. The SDK refuses a tool the server doesn't list,
	// but this must not depend on it.
	if s.mesh == nil {
		return mcpToolRequest{}, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", toolName)}
	}
	message := serializable.NewMap()
	if len(arguments) > 0 && string(arguments) != "null" {
		v, err := serializable.ReadRawJSON(bytes.NewReader(arguments))
		if err != nil {
			return mcpToolRequest{}, &mcpInputError{"the arguments are not valid JSON"}
		}
		m, ok := v.(serializable.VMap)
		if !ok {
			return mcpToolRequest{}, &mcpInputError{"the arguments must be an object"}
		}
		message = m
	}

	// The checks read the mesh and the boundaries, which on a mesh with
	// cloud config are calls to the configuration server, so they run
	// outside the write transaction, as handleCreated does for REST.
	toStart, err := tx.DoTx(ctx, s.api.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*mcpToolCallToStart, error) {
		return s.checkToolCall(ctx, toolName, message)
	})
	if err != nil {
		return mcpToolRequest{}, err
	}
	return tx.DoTx(ctx, s.api.db, nil, func(ctx context.Context) (mcpToolRequest, error) {
		return s.startToolCall(ctx, toStart)
	})
}

// mcpToolCallToStart is what a tool call reads and checks before it writes.
type mcpToolCallToStart struct {
	// convo is the conversation with the client's external ID, or nil when
	// the call creates a conversation.
	convo       *runtime.Conversation
	mesh        *mesh.Mesh
	toolName    string
	message     serializable.VMap
	requestTags []*conversation.Tag
}

// checkToolCall reads the conversation with the client's external ID, if
// there is one, and its mesh version, and checks the call against the
// boundaries. Without one, the call creates a conversation with the
// conversation options, which serve checked.
func (s *mcpMeshServer) checkToolCall(ctx context.Context, toolName string, message serializable.VMap) (*mcpToolCallToStart, error) {
	toStart := &mcpToolCallToStart{mesh: s.mesh, toolName: toolName, message: message}
	target, attributes := s.boundaryTarget, s.boundaryConversation
	if s.externalID.HasValue() {
		convo, err := s.api.convoStore.GetByExternalID(ctx, s.externalID.Value())
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			if convo.MeshID != s.meshID {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "this conversation belongs to a different mesh"}
			}
			if convo.MeshVersionID != s.meshVersionID {
				if toStart.mesh, err = buildMeshVersion(ctx, s.api.meshProvider, convo.MeshVersionID); err != nil {
					return nil, err
				}
			}
			toStart.convo = convo
			target, attributes = conversationTarget(convo), convo.BoundaryConversation()
		}
	}
	if !slices.ContainsFunc(toStart.mesh.Intents(), func(i *mesh.IntentDescription) bool { return i.Name == toolName }) {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q", toolName)}
	}
	decision, err := s.api.boundaries.decide(ctx, s.decisions, target, s.caller,
		func(mesh boundary.Mesh, route *boundary.Route, caller boundary.CallerAttributes, boundaries []*boundary.Boundary) *boundary.Decision {
			return boundary.CheckRequestCreate(ctx, boundaries, caller, mesh, route, attributes, toolName, boundary.NewRequest(s.requestTags))
		})
	if err != nil {
		return nil, err
	}
	if decision.Refused() {
		return nil, &mcpInputError{refusalText(decision, s.caller)}
	}
	toStart.requestTags = decidedRequestTags(decision, s.requestTags)
	return toStart, nil
}

// startToolCall starts the request of a tool call that checkToolCall checked,
// creating its conversation first if it has none.
func (s *mcpMeshServer) startToolCall(ctx context.Context, toStart *mcpToolCallToStart) (mcpToolRequest, error) {
	convo := toStart.convo
	if convo == nil {
		var err error
		convo, err = s.api.convoStore.NewConversation(ctx, s.meshID, s.meshVersionID, s.convoOpts...)
		if err != nil {
			return mcpToolRequest{}, err
		}
		trace.Start(trace.ForConversation(ctx, convo), convo.ID(), s.graph.BuildSnapshot())
	}

	// The tool's type says where a reference can be, so the arguments are
	// checked before their references are.
	m := toStart.mesh
	message, err := m.CheckInput(toStart.toolName, toStart.message)
	if err != nil {
		return mcpToolRequest{}, mcpRequestError(err)
	}
	invalidRefs, err := invalidInputReferences(ctx, convo, message)
	if err != nil {
		return mcpToolRequest{}, err
	}
	if len(invalidRefs) > 0 {
		return mcpToolRequest{}, &mcpInputError{"the arguments contain invalid references"}
	}
	requestID, err := m.Request(ctx, convo, toStart.toolName, message, conversation.WithRequestTags(toStart.requestTags))
	if err != nil {
		return mcpToolRequest{}, mcpRequestError(err)
	}
	return mcpToolRequest{convo: convo, requestID: requestID}, nil
}

// mcpRequestError is the error a tool call answers with when its request
// cannot start. A refusal the client can act on is a tool error.
func mcpRequestError(err error) error {
	if retryLater, ok := errors.AsT[*errors.RetryLaterError](err); ok {
		return &mcpInputError{retryLater.Message}
	}
	if ce, ok := errors.AsT[errors.CategorizedError](err); ok && ce.ErrorCategory() == errors.ErrorCategoryValidation {
		msg := "the arguments are invalid"
		if me, ok := errors.AsT[errors.ErrorWithMessage](err); ok {
			msg = me.ErrorMessage()
		}
		return &mcpInputError{msg}
	}
	return err
}

// continueToolCall continues a tool call that waited on a mesh task, with the
// client's answer. A call with no answer to the task asks again.
func (s *mcpMeshServer) continueToolCall(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
	parts := strings.Split(req.Params.RequestState, ".")
	if len(parts) != 3 {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid requestState"}
	}
	conversationID, requestID, meshTaskIDStr := parts[0], parts[1], parts[2]
	meshTaskID, err := common.ParseID[conversation.RequestOutput](meshTaskIDStr)
	if err != nil {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid requestState"}
	}

	type continued struct {
		toolRequest mcpToolRequest
		ask         optional.Optional[conversation.RequestOutput]
	}
	res, err := tx.DoTx(ctx, s.api.db, &tx.Opts{}, func(ctx context.Context) (continued, error) {
		toolRequest, _, err := s.loadToolRequest(ctx, conversationID, requestID)
		if err != nil {
			return continued{}, err
		}
		meshTask, err := openTask(ctx, toolRequest.convo, toolRequest.requestID, meshTaskID)
		if mcpTaskNotOpen(err) {
			return continued{toolRequest: toolRequest}, nil
		}
		if err != nil {
			return continued{}, err
		}
		answer, ok := req.Params.InputResponses[meshTaskIDStr]
		if !ok {
			return continued{toolRequest: toolRequest, ask: optional.Of(meshTask)}, nil
		}
		m, err := buildMeshVersion(ctx, s.api.meshProvider, toolRequest.convo.MeshVersionID)
		if err != nil {
			return continued{}, err
		}
		return continued{toolRequest: toolRequest}, answerMeshTask(ctx, m, toolRequest, meshTask, answer)
	})
	if err != nil {
		return nil, err
	}
	if res.ask.HasValue() {
		return s.inputRequired(ctx, req, res.toolRequest, res.ask.Value())
	}
	return s.awaitToolResult(ctx, req, res.toolRequest, optional.Of(meshTaskID))
}

// awaitToolResult waits for a request to end, or to wait on a mesh task, and
// reports its messages as progress on the way. It reads the outputs after the
// given one.
func (s *mcpMeshServer) awaitToolResult(ctx context.Context, req *sdk.CallToolRequest, toolRequest mcpToolRequest, after optional.Optional[conversation.RequestOutputID]) (*sdk.CallToolResult, error) {
	opts := []conversation.GetRequestOutputsOption{runtime.LoadInNewTx(s.api.db)}
	if after.HasValue() {
		opts = append(opts, conversation.GetRequestOutputsOptionAfter{After: after.Value()})
	}
	progressToken := req.Params.GetProgressToken()
	progress := 0
	for output, err := range toolRequest.convo.GetRequestOutputs(ctx, toolRequest.requestID, opts...) {
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			return nil, err
		}
		switch output.OutputType {
		case conversation.RequestOutputTypeMessage, conversation.RequestOutputTypeThinking:
			text := mcpText(output.Data)
			if progressToken == nil || text == "" {
				continue
			}
			progress++
			err := req.Session.NotifyProgress(ctx, &sdk.ProgressNotificationParams{ProgressToken: progressToken, Message: text, Progress: float64(progress)})
			if err != nil {
				log.LogAttrs(ctx, slog.LevelDebug, "error sending progress", slog.Any("error", err))
			}
		case conversation.RequestOutputTypeResponse, conversation.RequestOutputTypeError, conversation.RequestOutputTypeCancelled:
			return mcpToolResult(output), nil
		case conversation.RequestOutputTypeTask:
			return s.inputRequired(ctx, req, toolRequest, output)
		}
	}
	// The client disconnected, and an MCP client does not come back to a call.
	s.cancelToolRequest(ctx, toolRequest)
	return nil, ctx.Err()
}

// inputRequired asks the client to answer a mesh task. A client that cannot
// ends the call, and its request is cancelled.
func (s *mcpMeshServer) inputRequired(ctx context.Context, req *sdk.CallToolRequest, toolRequest mcpToolRequest, meshTask conversation.RequestOutput) (*sdk.CallToolResult, error) {
	elicitation, ok := mcpTaskElicitation(meshTask)
	if ok && mcpClientTakesInputRequests(req.Session) {
		return &sdk.CallToolResult{
			InputRequests: sdk.InputRequestMap{meshTask.ID.ExternalRepresentation(): elicitation},
			RequestState:  toolRequest.requestState(meshTask.ID),
		}, nil
	}
	s.cancelToolRequest(ctx, toolRequest)
	return mcpErrorResult(mcpUnanswerableTaskMessage(meshTask) + " The request was cancelled."), nil
}

func (s *mcpMeshServer) cancelToolRequest(ctx context.Context, toolRequest mcpToolRequest) {
	ctx = context.WithoutCancel(ctx)
	_, err := tx.DoTx(ctx, s.api.db, &tx.Opts{}, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, toolRequest.convo.CancelRequest(ctx, toolRequest.requestID)
	})
	if err != nil && !errors.Is(err, conversation.ErrRequestNotActive) {
		log.LogAttrs(ctx, slog.LevelInfo, "error cancelling tool request", slog.Any("error", err))
	}
}

// errMCPTaskNotFound is the error for a task ID that names no request of
// this mesh.
var errMCPTaskNotFound = &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "task not found"}

// loadToolRequest finds the request of a tool call, which must be in a
// conversation of this mesh.
func (s *mcpMeshServer) loadToolRequest(ctx context.Context, conversationID, requestID string) (mcpToolRequest, *convdb.ConversationRequest, error) {
	convo, err := s.api.convoStore.Get(ctx, conversationID)
	if errors.Is(err, sql.ErrNoRows) || mcpInvalidID(err) || (err == nil && (convo == nil || convo.MeshID != s.meshID)) {
		return mcpToolRequest{}, nil, errMCPTaskNotFound
	}
	if err != nil {
		return mcpToolRequest{}, nil, err
	}
	request, err := convo.GetRequest(ctx, conversation.RequestID(requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return mcpToolRequest{}, nil, errMCPTaskNotFound
	}
	if err != nil {
		return mcpToolRequest{}, nil, err
	}
	return mcpToolRequest{convo: convo, requestID: conversation.RequestID(requestID)}, request, nil
}

func mcpInvalidID(err error) bool {
	ce, ok := errors.AsT[errors.CategorizedError](err)
	return ok && ce.ErrorCategory() == errors.ErrorCategoryValidation
}

// mcpTaskNotOpen reports whether openTask failed because the mesh task is
// not open.
func mcpTaskNotOpen(err error) bool {
	ce, ok := errors.AsT[errors.CategorizedError](err)
	return ok && (ce.ErrorCategory() == errors.ErrorCategoryNotFound || ce.ErrorCategory() == errors.ErrorCategoryConflict)
}

// answerMeshTask completes a mesh task with an accepted elicitation, and
// cancels it when the user declined or dismissed it.
func answerMeshTask(ctx context.Context, m *mesh.Mesh, toolRequest mcpToolRequest, meshTask conversation.RequestOutput, answer sdk.InputResponse) error {
	elicited, ok := answer.(*sdk.ElicitResult)
	if !ok {
		return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "the answer to an elicitation must be an elicitation result"}
	}
	if elicited.Action != "accept" {
		return cancelTask(ctx, m, toolRequest.convo, toolRequest.requestID, meshTask)
	}
	content := elicited.Content
	if content == nil {
		content = map[string]any{}
	}
	if schema, ok := mcpTaskOutputSchema(meshTask); ok {
		if _, jsonProperties, ok := mcpElicitationForm(schema); ok {
			var err error
			content, err = mcpDecodeJSONProperties(content, jsonProperties)
			if err != nil {
				return err
			}
		}
	}
	b, err := json.Marshal(content)
	if err != nil {
		return err
	}
	output, err := serializable.ReadRawJSON(bytes.NewReader(b))
	if err != nil {
		return err
	}
	err = completeTask(ctx, m, toolRequest.convo, toolRequest.requestID, meshTask, output)
	if ce, ok := errors.AsT[errors.CategorizedError](err); ok && ce.ErrorCategory() == errors.ErrorCategoryValidation {
		return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "the answer does not match the requested schema: " + err.Error()}
	}
	return err
}

// mcpTask is a task of the Tasks extension: the request of a tool call.
type mcpTask struct {
	TaskID         string              `json:"taskId"`
	Status         string              `json:"status"`
	StatusMessage  string              `json:"statusMessage,omitempty"`
	CreatedAt      time.Time           `json:"createdAt"`
	LastUpdatedAt  time.Time           `json:"lastUpdatedAt"`
	TTLMs          *int64              `json:"ttlMs"`
	PollIntervalMs int64               `json:"pollIntervalMs,omitempty"`
	InputRequests  sdk.InputRequestMap `json:"inputRequests,omitempty"`
	Result         *sdk.CallToolResult `json:"result,omitempty"`
}

type mcpTaskResult struct {
	sdk.ResultBase
	ResultType string `json:"resultType"`
	mcpTask
}

type mcpTaskAckResult struct {
	sdk.ResultBase
	ResultType string `json:"resultType"`
}

type mcpTaskParams struct {
	sdk.ParamsBase
	TaskID string `json:"taskId"`
}

type mcpUpdateTaskParams struct {
	sdk.ParamsBase
	TaskID         string               `json:"taskId"`
	InputResponses sdk.InputResponseMap `json:"inputResponses"`
}

func (s *mcpMeshServer) handleGetTask(ctx context.Context, ss *sdk.ServerSession, params *mcpTaskParams) (*mcpTaskResult, error) {
	conversationID, requestID, ok := strings.Cut(params.TaskID, ".")
	if !ok {
		return nil, errMCPTaskNotFound
	}
	type loaded struct {
		toolRequest mcpToolRequest
		request     *convdb.ConversationRequest
		outputs     []conversation.RequestOutput
	}
	l, err := tx.DoTx(ctx, s.api.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (loaded, error) {
		toolRequest, request, err := s.loadToolRequest(ctx, conversationID, requestID)
		if err != nil {
			return loaded{}, err
		}
		l := loaded{toolRequest: toolRequest, request: request}
		for output, err := range toolRequest.convo.GetRequestOutputs(ctx, toolRequest.requestID, conversation.GetRequestOutputsOptionNonBlocking{}) {
			if err != nil {
				return loaded{}, err
			}
			l.outputs = append(l.outputs, output)
		}
		return l, nil
	})
	if err != nil {
		return nil, err
	}

	task := mcpTask{
		TaskID:         params.TaskID,
		CreatedAt:      l.request.CreatedAt,
		LastUpdatedAt:  l.request.UpdatedAt,
		PollIntervalMs: mcpTaskPollInterval.Milliseconds(),
	}
	progress := readMCPRequestProgress(l.outputs)
	switch {
	case progress.final.HasValue() && progress.final.Value().OutputType == conversation.RequestOutputTypeCancelled:
		task.Status = "cancelled"
	case progress.final.HasValue():
		task.Status = "completed"
		task.Result = mcpToolResult(progress.final.Value())
	case progress.openMeshTask.HasValue():
		meshTask := progress.openMeshTask.Value()
		// A client that can't answer sees the task working, and can cancel it.
		if elicitation, ok := mcpTaskElicitation(meshTask); ok && mcpClientTakesElicitation(ss) {
			task.Status = "input_required"
			task.InputRequests = sdk.InputRequestMap{meshTask.ID.ExternalRepresentation(): elicitation}
		} else {
			task.Status = "working"
			task.StatusMessage = mcpUnanswerableTaskMessage(meshTask)
		}
	default:
		task.Status = "working"
		task.StatusMessage = progress.lastMessage
	}
	return &mcpTaskResult{ResultType: "complete", mcpTask: task}, nil
}

// handleUpdateTask answers the mesh tasks a task waits on. Answers to mesh
// tasks that are not open are ignored.
func (s *mcpMeshServer) handleUpdateTask(ctx context.Context, ss *sdk.ServerSession, params *mcpUpdateTaskParams) (*mcpTaskAckResult, error) {
	conversationID, requestID, ok := strings.Cut(params.TaskID, ".")
	if !ok {
		return nil, errMCPTaskNotFound
	}
	_, err := tx.DoTx(ctx, s.api.db, &tx.Opts{}, func(ctx context.Context) (struct{}, error) {
		toolRequest, _, err := s.loadToolRequest(ctx, conversationID, requestID)
		if err != nil {
			return struct{}{}, err
		}
		m, err := buildMeshVersion(ctx, s.api.meshProvider, toolRequest.convo.MeshVersionID)
		if err != nil {
			return struct{}{}, err
		}
		for meshTaskIDStr, answer := range params.InputResponses {
			meshTaskID, err := common.ParseID[conversation.RequestOutput](meshTaskIDStr)
			if err != nil {
				continue
			}
			meshTask, err := openTask(ctx, toolRequest.convo, toolRequest.requestID, meshTaskID)
			if mcpTaskNotOpen(err) {
				continue
			}
			if err != nil {
				return struct{}{}, err
			}
			if err := answerMeshTask(ctx, m, toolRequest, meshTask, answer); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		return nil, err
	}
	return &mcpTaskAckResult{ResultType: "complete"}, nil
}

// handleCancelTask cancels the request of a task. A request that already
// ended stays as it is.
func (s *mcpMeshServer) handleCancelTask(ctx context.Context, ss *sdk.ServerSession, params *mcpTaskParams) (*mcpTaskAckResult, error) {
	conversationID, requestID, ok := strings.Cut(params.TaskID, ".")
	if !ok {
		return nil, errMCPTaskNotFound
	}
	_, err := tx.DoTx(ctx, s.api.db, &tx.Opts{}, func(ctx context.Context) (struct{}, error) {
		toolRequest, _, err := s.loadToolRequest(ctx, conversationID, requestID)
		if err != nil {
			return struct{}{}, err
		}
		err = toolRequest.convo.CancelRequest(ctx, toolRequest.requestID)
		if errors.Is(err, conversation.ErrRequestNotActive) {
			return struct{}{}, nil
		}
		return struct{}{}, err
	})
	if err != nil {
		return nil, err
	}
	return &mcpTaskAckResult{ResultType: "complete"}, nil
}

// mcpRequestProgress is where a request stands, read from its outputs.
type mcpRequestProgress struct {
	// final is the response, error or cancellation that ended the request.
	final optional.Optional[conversation.RequestOutput]
	// openMeshTask is the first mesh task with no answer.
	openMeshTask optional.Optional[conversation.RequestOutput]
	lastMessage  string
}

func readMCPRequestProgress(outputs []conversation.RequestOutput) mcpRequestProgress {
	var progress mcpRequestProgress
	answered := map[conversation.RequestOutputID]bool{}
	for _, output := range outputs {
		if output.OutputType == conversation.RequestOutputTypeTaskResponse && output.InReplyTo.HasValue() {
			answered[output.InReplyTo.Value()] = true
		}
	}
	for _, output := range outputs {
		switch output.OutputType {
		case conversation.RequestOutputTypeMessage:
			if text := mcpText(output.Data); text != "" {
				progress.lastMessage = text
			}
		case conversation.RequestOutputTypeTask:
			if !answered[output.ID] && !progress.openMeshTask.HasValue() {
				progress.openMeshTask = optional.Of(output)
			}
		case conversation.RequestOutputTypeResponse, conversation.RequestOutputTypeError, conversation.RequestOutputTypeCancelled:
			progress.final = optional.Of(output)
		}
	}
	return progress
}

// mcpToolResult is the result of a tool call whose request ended with an
// output.
func mcpToolResult(output conversation.RequestOutput) *sdk.CallToolResult {
	switch output.OutputType {
	case conversation.RequestOutputTypeResponse:
		b, _ := serializable.AppendRawJSON(nil, output.Data)
		return &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: string(b)}},
			StructuredContent: serializable.JsonMarshaller{Value: output.Data},
		}
	case conversation.RequestOutputTypeError:
		return mcpErrorResult(mcpText(output.Data))
	default:
		return mcpErrorResult("The request was cancelled.")
	}
}

func mcpErrorResult(message string) *sdk.CallToolResult {
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: message}}, IsError: true}
}

func mcpUnanswerableTaskMessage(meshTask conversation.RequestOutput) string {
	return fmt.Sprintf("The request needs input for task %q, which this client cannot provide.", mcpMeshTaskType(meshTask))
}

// mcpTaskElicitation asks for the output of a mesh task as a form. It
// reports false when the task has no object output schema.
func mcpTaskElicitation(meshTask conversation.RequestOutput) (*sdk.ElicitParams, bool) {
	schema, ok := mcpTaskOutputSchema(meshTask)
	if !ok {
		return nil, false
	}
	form, _, ok := mcpElicitationForm(schema)
	if !ok {
		return nil, false
	}

	meta := sdk.Meta{mcpMetaOutputSchema: schema}
	data := conversation.ReadTaskData(meshTask.Data)
	if data.Kind == conversation.TaskKindToolCallApproval {
		return &sdk.ElicitParams{Meta: meta, Mode: "form", Message: mcpApprovalMessage(data.Details), RequestedSchema: form}, true
	}
	message := fmt.Sprintf("Input is needed for task %q.", mcpMeshTaskType(meshTask))
	if input, ok := data.Details.Get("input"); ok && input != nil {
		if text := mcpText(input); text != "{}" {
			message += "\n\n" + text
		}
	}
	if presentations, ok := data.Details.Get("presentations"); ok && presentations != nil {
		if list, err := serializable.ToRawDeserializedJSON(presentations); err == nil {
			if l, ok := list.([]any); ok && len(l) > 0 {
				meta[mcpMetaPresentations] = l
			}
		}
	}
	return &sdk.ElicitParams{Meta: meta, Mode: "form", Message: message, RequestedSchema: form}, true
}

// mcpApprovalMessage asks the user whether a tool call may be made, showing
// the call.
func mcpApprovalMessage(approval serializable.VMap) string {
	message := "May this tool call be made?"
	if text, ok := serializable.GetMapValue[string](approval, "message"); ok && text != "" {
		message = text
	}
	if tool, ok := approval.Get("tool"); ok && tool != nil {
		message += "\n\nTool: " + mcpText(tool)
	}
	if arguments, ok := approval.Get("arguments"); ok && arguments != nil {
		message += "\nArguments: " + mcpText(arguments)
	}
	return message
}

// mcpTaskOutputSchema returns the schema of what completes a mesh task.
func mcpTaskOutputSchema(meshTask conversation.RequestOutput) (map[string]any, bool) {
	schemaValue := conversation.ReadTaskData(meshTask.Data).ResponseSchema
	if schemaValue == nil {
		return nil, false
	}
	deserialized, err := serializable.ToRawDeserializedJSON(schemaValue)
	if err != nil {
		return nil, false
	}
	schema, ok := deserialized.(map[string]any)
	return schema, ok
}

// mcpElicitationForm makes an elicitation form of an object schema. A form
// holds only top-level properties of simple types, so any other property
// becomes a string that holds the value as JSON. jsonProperties names those
// properties. It reports false for a schema that is not an object.
func mcpElicitationForm(schema map[string]any) (form map[string]any, jsonProperties map[string]bool, ok bool) {
	if schema["type"] != "object" {
		return nil, nil, false
	}
	properties, _ := schema["properties"].(map[string]any)
	formProperties := make(map[string]any, len(properties))
	jsonProperties = map[string]bool{}
	for name, p := range properties {
		property, _ := p.(map[string]any)
		if mcpFormProperty(property) {
			formProperties[name] = property
			continue
		}
		description, _ := property["description"].(string)
		jsonProperty := map[string]any{
			"type":        "string",
			"description": strings.TrimSpace(description + " A JSON value that matches this property in the schema in _meta[\"" + mcpMetaOutputSchema + "\"]."),
		}
		if title, ok := property["title"]; ok {
			jsonProperty["title"] = title
		}
		formProperties[name] = jsonProperty
		jsonProperties[name] = true
	}
	form = map[string]any{"type": "object", "properties": formProperties}
	if required, ok := schema["required"]; ok {
		form["required"] = required
	}
	return form, jsonProperties, true
}

// mcpFormProperty reports whether a property fits an elicitation form: a
// string, number, boolean or list of enum values.
func mcpFormProperty(property map[string]any) bool {
	switch property["type"] {
	case "string", "number", "integer", "boolean":
		return true
	case "array":
		items, ok := property["items"].(map[string]any)
		return ok && (items["enum"] != nil || items["anyOf"] != nil)
	}
	return false
}

// mcpDecodeJSONProperties reads the properties of a form answer that hold
// JSON. A client that read the full schema may send the value itself, which
// is kept as it is.
func mcpDecodeJSONProperties(content map[string]any, jsonProperties map[string]bool) (map[string]any, error) {
	decoded := make(map[string]any, len(content))
	for name, value := range content {
		if s, ok := value.(string); ok && jsonProperties[name] {
			var v any
			if err := json.Unmarshal([]byte(s), &v); err != nil {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("property %q must hold a JSON value", name)}
			}
			value = v
		}
		decoded[name] = value
	}
	return decoded, nil
}

func mcpMeshTaskType(meshTask conversation.RequestOutput) string {
	data := conversation.ReadTaskData(meshTask.Data)
	if name, ok := serializable.GetMapValue[string](data.Details, "name"); ok && data.Kind == conversation.TaskKindClientTask {
		return name
	}
	return data.Kind
}

// mcpClientTakesInputRequests reports whether a tool call can return input
// requests to the client. Older clients get them as requests from the
// server, which a stateless server cannot send.
func mcpClientTakesInputRequests(ss *sdk.ServerSession) bool {
	params := ss.InitializeParams()
	return params != nil && params.ProtocolVersion >= mcpInputRequestsVersion && mcpClientTakesElicitation(ss)
}

// mcpClientTakesElicitation reports whether the client takes form
// elicitations. A client that names no mode takes forms.
func mcpClientTakesElicitation(ss *sdk.ServerSession) bool {
	params := ss.InitializeParams()
	if params == nil || params.Capabilities == nil || params.Capabilities.Elicitation == nil {
		return false
	}
	elicitation := params.Capabilities.Elicitation
	return elicitation.Form != nil || elicitation.URL == nil
}

func mcpClientTakesTasks(ss *sdk.ServerSession) bool {
	params := ss.InitializeParams()
	if params == nil || params.Capabilities == nil {
		return false
	}
	_, ok := params.Capabilities.Extensions[mcpTasksExtension]
	return ok
}

// mcpText returns a string value as it is, and any other value as JSON.
func mcpText(v serializable.Value) string {
	if s, ok := v.(serializable.VString); ok {
		return string(s)
	}
	b, err := serializable.AppendRawJSON(nil, v)
	if err != nil {
		return ""
	}
	return string(b)
}
