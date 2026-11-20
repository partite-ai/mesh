package rest

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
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
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

type MeshProvider interface {
	GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*meshgraph.Graph, error)
	// ResolveMeshVersion is GetMesh without reading the graph.
	ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error)
	// GetMeshVersion reports an error wrapping mesh.ErrVersionNotFound for a
	// version that does not exist.
	GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*meshgraph.Graph, error)
	// BuildMesh builds graph for queueing requests. Its agents run no steps
	// and make no tool calls: those run on a mesh built with the
	// conversation's boundaries.
	BuildMesh(graph *meshgraph.Graph) (*mesh.Mesh, error)
}

// buildMeshVersion builds mesh version meshVersionID for queueing requests.
func buildMeshVersion(ctx context.Context, meshes MeshProvider, meshVersionID mesh.VersionID) (*mesh.Mesh, error) {
	graph, err := meshes.GetMeshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}
	return meshes.BuildMesh(graph)
}

// extIDPrefix starts a conversation path segment that names a conversation by
// its external ID rather than its ID.
const extIDPrefix = "extid="

type ConversationAPI struct {
	db             *tx.DB
	meshProvider   MeshProvider
	channelQueries convdb.NotificationChannelQueries
	convoStore     *runtime.ConversationStore
	assetStore     asset.AssetStore
	boundaries     boundaryChecker
	router         http.Handler
}

func NewConversationAPI(
	db *tx.DB,
	meshProvider MeshProvider,
	convoStore *runtime.ConversationStore,
	assetStore asset.AssetStore,
	boundaries BoundarySource,
	decisions DecisionRecorder,
) *ConversationAPI {
	mux := http.NewServeMux()
	a := &ConversationAPI{
		db:             db,
		meshProvider:   meshProvider,
		convoStore:     convoStore,
		assetStore:     assetStore,
		boundaries:     boundaryChecker{source: boundaries},
		channelQueries: convdb.NewNotificationChannelQueries(db),
		router:         recordDecisions(decisions, mux),
	}

	// The routes that read a body read it before they open a transaction.
	mux.Handle("POST /conversations", bufferRequestBody(http.HandlerFunc(a.handleCreateConversation)))
	mux.Handle("GET /conversations/{conversation_id}", a.txHandler(a.handleGetConversation, true))
	mux.Handle("GET /conversations/{conversation_id}/intents", a.txHandler(a.handleGetIntents, true))

	mux.Handle("POST /conversations/{conversation_id}/requests", bufferRequestBody(http.HandlerFunc(a.handleCreateRequest)))
	mux.Handle("GET /conversations/{conversation_id}/requests", a.txHandler(a.handleListRequests, true))
	mux.HandleFunc("GET /conversations/{conversation_id}/requests/{request_id}", a.handleGetRequest)
	mux.HandleFunc("GET /conversations/{conversation_id}/requests/{request_id}/events", a.handleGetRequestEvents)
	mux.Handle("POST /conversations/{conversation_id}/requests/{request_id}/cancel", a.txHandler(a.handleCancelRequest, false))
	mux.Handle("POST /conversations/{conversation_id}/requests/{request_id}/tasks/{task_id}/complete", bufferRequestBody(a.txHandler(a.handleCompleteTask, false)))
	mux.Handle("POST /conversations/{conversation_id}/requests/{request_id}/tasks/{task_id}/cancel", a.txHandler(a.handleCancelTask, false))

	mux.Handle("POST /conversations/{conversation_id}/resources", bufferRequestBody(a.txHandler(a.handleAddResources, false)))
	mux.Handle("GET /conversations/{conversation_id}/resources", a.txHandler(a.handleListResources, true))
	mux.Handle("GET /conversations/{conversation_id}/resources/{handle}/content", a.txHandler(a.handleGetResourceContent, true))
	return a
}

func (a *ConversationAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.router.ServeHTTP(w, r)
}

func (a *ConversationAPI) txHandler(f func(*http.Request) response, readonly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx, commit, done, err := a.db.TransactionCtx(ctx, &tx.Opts{
			ReadOnly: readonly,
		})
		if err != nil {
			log.LogAttrs(ctx, slog.LevelError, "error starting transaction", slog.Any("error", err))
			resp := &errorResponse{
				err: errors.Enhanced(err).WithUserMessage("error starting transaction"),
			}
			resp.WriteResponse(w)
			return
		}
		done = sync.OnceFunc(done)
		defer done()

		resp := f(r.WithContext(ctx))
		if resp.CanCommit() {
			err := commit()
			if err != nil {
				log.LogAttrs(ctx, slog.LevelError, "error committing transaction", slog.Any("error", err))
				// The response isn't written, so content it holds open is
				// closed here.
				if closer, ok := resp.(io.Closer); ok {
					closer.Close()
				}
				resp := &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error committing transaction"),
				}
				resp.WriteResponse(w)
				return
			}
		}
		// The transaction ends before the response is written, so a client
		// that reads slowly doesn't hold it open.
		done()
		resp.WriteResponse(w)
	}
}

// created is what a POST that made a request hands to the step after its
// transaction: the response to send as is, or the conversation and request to
// wait on or stream.
type created struct {
	location  string
	body      map[string]any
	convo     *runtime.Conversation
	requestID conversation.RequestID
}

// handleCreated runs check in a read-only transaction and create in a write
// transaction. check reads the mesh and the boundaries, which on a mesh with
// cloud config are calls to the configuration server; a write transaction on
// SQLite holds a lock that stops every other write in the process, so those
// calls must not run in it. It then answers in the form the Accept header and
// wait parameter ask for: the created resource as JSON, the same once its
// request leaves running, or the request's events.
func handleCreated[T any](a *ConversationAPI, w http.ResponseWriter, r *http.Request, check func(r *http.Request) (T, response), create func(r *http.Request, checked T) (*created, response)) {
	mediaType, ok := negotiateMediaType(r, []string{"application/json", "text/event-stream", "application/jsonl", "application/x-ndjson"})
	if !ok {
		varyAcceptResponse{notAcceptableResponse{}}.WriteResponse(w)
		return
	}
	wait, waitResp := requestWait(r)
	if waitResp != nil {
		waitResp.WriteResponse(w)
		return
	}

	var failed response
	checked, err := tx.DoTx(r.Context(), a.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (T, error) {
		checked, resp := check(r.WithContext(ctx))
		if resp != nil {
			failed = resp
			return checked, errors.New("not checked")
		}
		return checked, nil
	})
	var made *created
	if failed == nil && err == nil {
		made, err = tx.DoTx(r.Context(), a.db, nil, func(ctx context.Context) (*created, error) {
			made, resp := create(r.WithContext(ctx), checked)
			// Only a request has events to stream. Refusing here rolls back
			// what create made, so a refused POST makes nothing.
			if resp == nil && mediaType != "application/json" && made.requestID == "" {
				resp = varyAcceptResponse{notAcceptableResponse{}}
			}
			if resp != nil {
				failed = resp
				return nil, errors.New("not created")
			}
			return made, nil
		})
	}
	if failed != nil {
		failed.WriteResponse(w)
		return
	}
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error creating", slog.Any("error", err))
		errorResponse{err}.WriteResponse(w)
		return
	}

	if mediaType != "application/json" {
		w.Header().Set("Location", made.location)
		a.streamRequestEvents(w, r, made.convo, made.requestID, mediaType, http.StatusCreated, optional.Optional[conversation.RequestOutputID]{})
		return
	}

	if made.requestID != "" && wait > 0 {
		requestBody, resp := a.waitForRequest(r.Context(), made.convo, made.requestID, wait)
		if resp != nil {
			resp.WriteResponse(w)
			return
		}
		if _, ok := made.body["request"]; ok {
			made.body["request"] = requestBody
		} else {
			made.body = requestBody
		}
	}
	createdResponse{location: made.location, data: made.body}.WriteResponse(w)
}

// conversationToCreate is what POST /conversations reads and checks before it
// writes.
type conversationToCreate struct {
	graph   *meshgraph.Graph
	mesh    *mesh.Mesh
	options []runtime.ConversationOption
	// input is nil when the POST starts no request.
	input       serializable.VMap
	intentName  string
	attachments []*multipart.FileHeader
	requestTags []*conversation.Tag
}

func (a *ConversationAPI) handleCreateConversation(w http.ResponseWriter, r *http.Request) {
	handleCreated(a, w, r, a.checkConversation, a.createConversation)
}

// checkConversation reads the body of POST /conversations and its mesh, and
// checks the conversation and its request against the boundaries.
func (a *ConversationAPI) checkConversation(r *http.Request) (*conversationToCreate, response) {
	var body createConversationBody
	attachments, resp := readBody(r, &body, true)
	if resp != nil {
		return nil, resp
	}

	meshID, meshOrdinal, meshLabel, routeID, resp := body.target()
	if resp != nil {
		return nil, resp
	}
	input, resp := body.input()
	if resp != nil {
		return nil, resp
	}
	if input == nil && (len(attachments) > 0 || body.Intent.HasValue()) {
		return nil, parameterErrorResponse{"input", "input is required with intent or attachments"}
	}

	graph, err := a.meshProvider.GetMesh(r.Context(), meshID, meshOrdinal, meshLabel, routeID)
	if err != nil {
		// An ID that does not parse names no mesh or route either.
		ce, invalid := errors.AsT[errors.CategorizedError](err)
		if errors.Is(err, sql.ErrNoRows) || (invalid && ce.ErrorCategory() == errors.ErrorCategoryValidation) {
			log.LogAttrs(r.Context(), slog.LevelInfo, "mesh not found", slog.Any("error", err))
			return nil, notFoundResponse{"mesh or route not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error getting mesh")}
	}
	m, err := a.meshProvider.BuildMesh(graph)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error building mesh", slog.Any("error", err))
		return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error getting mesh")}
	}
	toCreate := &conversationToCreate{graph: graph, mesh: m, input: input, attachments: attachments}
	if input != nil {
		if toCreate.intentName, resp = pickIntent(m, body.Intent); resp != nil {
			return nil, resp
		}
	}

	toCreate.options, resp = body.options(r.Context(), a.channelQueries, "notification_channel")
	if resp != nil {
		return nil, resp
	}
	caller := boundary.CallerFromContext(r.Context())
	target := boundaryTarget{meshVersionID: string(graph.VersionID), accessPointID: caller.AccessPointID}
	if routeID.HasValue() {
		target.routeID = string(routeID.Value())
		toCreate.options = append(toCreate.options, runtime.WithRoute(target.routeID))
	}
	newConversation := newConversationAttributes(&body.newConversationSettings)
	decision, resp := a.boundaries.decideResponse(r.Context(), decisionRecorderFromContext(r.Context()), target, caller,
		func(mesh boundary.Mesh, route *boundary.Route, caller boundary.CallerAttributes, boundaries []*boundary.Boundary) *boundary.Decision {
			return boundary.CheckConversationCreate(r.Context(), boundaries, caller, mesh, route, newConversation)
		})
	if resp != nil {
		return nil, resp
	}
	toCreate.options = append(toCreate.options, decidedConversationOptions(decision, body.Tags)...)

	if input != nil {
		toCreate.requestTags, resp = a.checkRequest(r, target, applyBoundary(newConversation, decision), toCreate.intentName, nil)
		if resp != nil {
			return nil, resp
		}
	}
	return toCreate, nil
}

// createConversation creates the conversation POST /conversations checked,
// and starts its request if it has one.
func (a *ConversationAPI) createConversation(r *http.Request, toCreate *conversationToCreate) (*created, response) {
	convo, err := a.convoStore.NewConversation(r.Context(), toCreate.graph.MeshID, toCreate.graph.VersionID, toCreate.options...)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error creating conversation", slog.Any("error", err))
		return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error creating conversation")}
	}
	trace.Start(trace.ForConversation(r.Context(), convo), convo.ID(), toCreate.graph.BuildSnapshot())

	// Locations are relative, so they hold under any prefix the API is served
	// at, such as an access point's.
	made := &created{location: "conversations/" + convo.ID(), convo: convo}
	record, err := a.convoStore.GetRecord(r.Context(), convo.ID())
	if err != nil {
		return nil, errorResponse{err}
	}
	made.body = conversationJSON(record)

	if toCreate.input != nil {
		requestID, resp := a.sendMessage(r, toCreate.mesh, convo, toCreate.intentName, toCreate.input, toCreate.attachments, toCreate.requestTags)
		if resp != nil {
			return nil, resp
		}
		made.requestID = requestID
		request, resp := a.requestJSON(r.Context(), convo, requestID)
		if resp != nil {
			return nil, resp
		}
		made.body["request"] = request
	}
	return made, nil
}

// requestToCreate is what POST /conversations/{id}/requests reads and checks
// before it writes.
type requestToCreate struct {
	convo       *runtime.Conversation
	mesh        *mesh.Mesh
	intentName  string
	input       serializable.VMap
	attachments []*multipart.FileHeader
	tags        []*conversation.Tag
}

func (a *ConversationAPI) handleCreateRequest(w http.ResponseWriter, r *http.Request) {
	handleCreated(a, w, r, a.checkRequestToCreate, a.createRequest)
}

// checkRequestToCreate reads the conversation and body of POST
// /conversations/{id}/requests and the conversation's mesh, and checks the
// request against the boundaries.
func (a *ConversationAPI) checkRequestToCreate(r *http.Request) (*requestToCreate, response) {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return nil, resp
	}

	var body createRequestBody
	attachments, resp := readBody(r, &body, true)
	if resp != nil {
		return nil, resp
	}
	input, resp := parseInput(body.Input)
	if resp != nil {
		return nil, resp
	}
	if input == nil {
		return nil, parameterErrorResponse{"input", "input is required"}
	}
	if err := common.CheckTags(body.Tags); err != nil {
		return nil, parameterErrorResponse{"tags", "tags " + err.Error()}
	}

	m, err := buildMeshVersion(r.Context(), a.meshProvider, convo.MeshVersionID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error getting mesh")}
	}
	intentName, resp := pickIntent(m, body.Intent)
	if resp != nil {
		return nil, resp
	}
	tags, resp := a.checkRequest(r, conversationTarget(convo), convo.BoundaryConversation(), intentName, commonToConversationTags(body.Tags))
	if resp != nil {
		return nil, resp
	}
	return &requestToCreate{convo: convo, mesh: m, intentName: intentName, input: input, attachments: attachments, tags: tags}, nil
}

// createRequest starts the request POST /conversations/{id}/requests checked.
func (a *ConversationAPI) createRequest(r *http.Request, toCreate *requestToCreate) (*created, response) {
	requestID, resp := a.sendMessage(r, toCreate.mesh, toCreate.convo, toCreate.intentName, toCreate.input, toCreate.attachments, toCreate.tags)
	if resp != nil {
		return nil, resp
	}
	request, resp := a.requestJSON(r.Context(), toCreate.convo, requestID)
	if resp != nil {
		return nil, resp
	}
	return &created{
		location:  "requests/" + string(requestID),
		body:      request,
		convo:     toCreate.convo,
		requestID: requestID,
	}, nil
}

// pickIntent returns the intent a message is for: the one named, or the
// mesh's only intent when none is named.
func pickIntent(m *mesh.Mesh, named optional.Optional[string]) (string, response) {
	intents := m.Intents()
	if !named.HasValue() {
		if len(intents) == 1 {
			return intents[0].Name, nil
		}
		return "", parameterErrorResponse{"intent", "intent is required: the mesh has more than one"}
	}
	for _, intent := range intents {
		if intent.Name == named.Value() {
			return intent.Name, nil
		}
	}
	return "", parameterErrorResponse{"intent", "the mesh has no intent named " + named.Value()}
}

// checkRequest checks a request of intentName with tags in a conversation
// against the boundaries, and returns the tags the request is made with.
func (a *ConversationAPI) checkRequest(r *http.Request, target boundaryTarget, convo boundary.Conversation, intentName string, tags []*conversation.Tag) ([]*conversation.Tag, response) {
	caller := boundary.CallerFromContext(r.Context())
	decision, resp := a.boundaries.decideResponse(r.Context(), decisionRecorderFromContext(r.Context()), target, caller,
		func(mesh boundary.Mesh, route *boundary.Route, caller boundary.CallerAttributes, boundaries []*boundary.Boundary) *boundary.Decision {
			return boundary.CheckRequestCreate(r.Context(), boundaries, caller, mesh, route, convo, intentName, boundary.NewRequest(tags))
		})
	if resp != nil {
		return nil, resp
	}
	return decidedRequestTags(decision, tags), nil
}

// sendMessage ingests a message's attachments and adds the message to the
// conversation as a request of intentName.
func (a *ConversationAPI) sendMessage(r *http.Request, m *mesh.Mesh, convo *runtime.Conversation, intentName string, input serializable.VMap, attachments []*multipart.FileHeader, tags []*conversation.Tag) (conversation.RequestID, response) {
	added, resp := a.ingestFiles(r, convo, attachments)
	if resp != nil {
		return "", resp
	}
	attachmentHandles := make(map[string]string, len(added))
	for i, file := range attachments {
		attachmentHandles[file.Filename] = added[i].ID()
	}

	// An attached file is named in the input by an alias for the resource it
	// became, which is put in place before the check so that a field typed
	// for a resource takes it. The intent's type then says where a reference
	// can be, so the input is checked before its references are checked.
	input = withAttachmentsAsResources(input, attachmentHandles).(serializable.VMap)
	input, err := m.CheckInput(intentName, input)
	if err != nil {
		return "", errorResponse{err}
	}
	invalidRefs, err := invalidInputReferences(r.Context(), convo, input)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error reading conversation resources", slog.Any("error", err))
		return "", errorResponse{err}
	}
	if len(invalidRefs) > 0 {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid references in input", slog.Any("invalid_refs", invalidRefs))
		return "", parameterErrorResponse{"input", "input refers to an attachment or resource that is not there"}
	}

	var opts []conversation.RequestOption
	if len(tags) > 0 {
		opts = append(opts, conversation.WithRequestTags(tags))
	}
	requestID, err := m.Request(r.Context(), convo, intentName, input, opts...)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error processing mesh request", slog.Any("error", err))
		return "", errorResponse{err}
	}
	return requestID, nil
}

// ingestFiles stores files and adds each to the conversation as a resource.
func (a *ConversationAPI) ingestFiles(r *http.Request, convo *runtime.Conversation, files []*multipart.FileHeader) ([]resource.Handle, response) {
	added := make([]resource.Handle, 0, len(files))
	for _, file := range files {
		stored, err := func() (asset.Asset, error) {
			f, err := file.Open()
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return a.assetStore.StoreAsset(r.Context(), &asset.AssetInfo{
				Filename:      file.Filename,
				ContentType:   file.Header.Get("Content-Type"),
				ExposeToModel: true,
				Size:          file.Size,
				Body:          f,
			})
		}()
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error ingesting file", slog.Any("error", err))
			return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error ingesting file")}
		}
		addedResource, err := convo.AddResource(r.Context(), resource.NewFile(stored))
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error ingesting file", slog.Any("error", err))
			return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error ingesting file")}
		}
		added = append(added, addedResource)
	}
	return added, nil
}

func (a *ConversationAPI) handleGetConversation(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}
	record, err := a.convoStore.GetRecord(r.Context(), convo.ID())
	if err != nil {
		return errorResponse{err}
	}
	return jsonResponse{data: conversationJSON(record)}
}

func (a *ConversationAPI) handleGetIntents(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}
	m, err := buildMeshVersion(r.Context(), a.meshProvider, convo.MeshVersionID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return errorResponse{errors.Enhanced(err).WithUserMessage("error getting mesh")}
	}

	names := make([]string, 0)
	for _, intent := range m.Intents() {
		names = append(names, intent.Name)
	}
	// Intents are listed for a request with no tags, since none is being made.
	listed, err := a.boundaries.listedIntents(r.Context(), conversationTarget(convo), boundary.CallerFromContext(r.Context()), convo.BoundaryConversation(), boundary.NewRequest(nil), names)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error checking boundaries", slog.Any("error", err))
		return errorResponse{err}
	}

	intents := make([]map[string]any, 0)
	for _, intent := range m.Intents() {
		if !slices.Contains(listed, intent.Name) {
			continue
		}
		responses := make([]map[string]any, 0, len(intent.Responses))
		for _, resp := range intent.Responses {
			responses = append(responses, map[string]any{
				"name":        resp.Name,
				"description": resp.Description,
				"schema":      serializable.JsonSchemaFromType(resp.MessageType),
			})
		}
		intents = append(intents, map[string]any{
			"name":        intent.Name,
			"description": intent.Description,
			"schema":      serializable.JsonSchemaFromType(intent.InputMessageType),
			"responses":   responses,
		})
	}
	return jsonResponse{data: map[string]any{"intents": intents}}
}

const (
	// requestListLimit is how many requests a page holds unless limit asks
	// for fewer.
	requestListLimit = 10
	// listedOpenTaskLimit is how many open tasks a listed request shows.
	listedOpenTaskLimit = 5
)

func (a *ConversationAPI) handleListRequests(r *http.Request) response {
	limit := requestListLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > requestListLimit {
			return parameterErrorResponse{"limit", fmt.Sprintf("limit must be an integer from 1 to %d", requestListLimit)}
		}
		limit = parsed
	}
	var afterID convdb.ConversationRequestID
	if raw := r.URL.Query().Get("after"); raw != "" {
		parsed, err := common.ParseID[convdb.ConversationRequest](raw)
		if err != nil {
			return parameterErrorResponse{"after", "after is not a request ID"}
		}
		afterID = parsed
	}
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}

	// One more request than the page holds says whether there is another page.
	requests, err := convo.RequestsAfter(r.Context(), afterID, limit+1)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting conversation requests", slog.Any("error", err))
		return errorResponse{errors.Enhanced(err).WithUserMessage("error getting conversation requests")}
	}
	more := len(requests) > limit
	if more {
		requests = requests[:limit]
	}
	requestIDs := make([]convdb.ConversationRequestID, len(requests))
	for i, req := range requests {
		requestIDs[i] = req.ID
	}
	outputs, err := convo.RequestStatusOutputs(r.Context(), requestIDs, listedOpenTaskLimit)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting request outputs", slog.Any("error", err))
		return errorResponse{errors.Enhanced(err).WithUserMessage("error getting request outputs")}
	}

	listed := make([]map[string]any, 0, len(requests))
	for _, req := range requests {
		listed = append(listed, requestRepresentation(req, outputs[req.ID]))
	}
	page := map[string]any{"requests": listed}
	if more {
		page["next"] = requests[len(requests)-1].ID.ExternalRepresentation()
	}
	return jsonResponse{data: page}
}

// handleGetRequest answers with the request's state, waiting first when the
// caller prefers to, for as long as the request runs.
func (a *ConversationAPI) handleGetRequest(w http.ResponseWriter, r *http.Request) {
	if _, ok := negotiateMediaType(r, []string{"application/json"}); !ok {
		varyAcceptResponse{notAcceptableResponse{}}.WriteResponse(w)
		return
	}
	wait, resp := requestWait(r)
	if resp != nil {
		resp.WriteResponse(w)
		return
	}
	convo, requestID, resp := a.resolveRequestInNewTx(r)
	if resp != nil {
		resp.WriteResponse(w)
		return
	}
	request, resp := a.waitForRequest(r.Context(), convo, requestID, wait)
	if resp != nil {
		resp.WriteResponse(w)
		return
	}
	jsonResponse{data: request}.WriteResponse(w)
}

func (a *ConversationAPI) handleGetRequestEvents(w http.ResponseWriter, r *http.Request) {
	mediaType, ok := negotiateMediaType(r, []string{"text/event-stream", "application/jsonl", "application/x-ndjson"})
	if !ok {
		varyAcceptResponse{notAcceptableResponse{}}.WriteResponse(w)
		return
	}
	var after optional.Optional[conversation.RequestOutputID]
	if lastEventID := r.Header.Get("Last-Event-ID"); lastEventID != "" {
		parsed, err := common.ParseID[conversation.RequestOutput](lastEventID)
		if err != nil {
			parameterErrorResponse{"Last-Event-ID", "Last-Event-ID is not an event ID"}.WriteResponse(w)
			return
		}
		after = optional.Of(parsed)
	}
	convo, requestID, resp := a.resolveRequestInNewTx(r)
	if resp != nil {
		resp.WriteResponse(w)
		return
	}
	a.streamRequestEvents(w, r, convo, requestID, mediaType, http.StatusOK, after)
}

func (a *ConversationAPI) handleCancelRequest(r *http.Request) response {
	convo, requestID, resp := a.resolveRequest(r)
	if resp != nil {
		return resp
	}
	if err := convo.CancelRequest(r.Context(), requestID); err != nil && !errors.Is(err, conversation.ErrRequestNotActive) {
		log.LogAttrs(r.Context(), slog.LevelError, "error cancelling request", slog.Any("error", err))
		return errorResponse{errors.Enhanced(err).WithUserMessage("error cancelling request")}
	}
	request, resp := a.requestJSON(r.Context(), convo, requestID)
	if resp != nil {
		return resp
	}
	return jsonResponse{data: request}
}

func (a *ConversationAPI) handleCompleteTask(r *http.Request) response {
	return a.answerTask(r, func(m *mesh.Mesh, convo *runtime.Conversation, requestID conversation.RequestID, task conversation.RequestOutput) response {
		output, err := serializable.ReadRawJSON(http.MaxBytesReader(nil, r.Body, maxJSONBodyBytes))
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error decoding task output", slog.Any("error", err))
			return bodyReadProblem(err, maxJSONBodyBytes, "the task output is not JSON")
		}
		if err := completeTask(r.Context(), m, convo, requestID, task, output); err != nil {
			if ce, ok := errors.AsT[errors.CategorizedError](err); ok && ce.ErrorCategory() == errors.ErrorCategoryValidation {
				log.LogAttrs(r.Context(), slog.LevelInfo, "task output failed schema validation", slog.Any("error", err))
				return parameterErrorResponse{"requestBody", err.Error()}
			}
			log.LogAttrs(r.Context(), slog.LevelError, "error completing task", slog.Any("error", err))
			return errorResponse{errors.Enhanced(err).WithUserMessage("error completing task")}
		}
		return nil
	})
}

func (a *ConversationAPI) handleCancelTask(r *http.Request) response {
	return a.answerTask(r, func(m *mesh.Mesh, convo *runtime.Conversation, requestID conversation.RequestID, task conversation.RequestOutput) response {
		if err := cancelTask(r.Context(), m, convo, requestID, task); err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error cancelling task", slog.Any("error", err))
			return errorResponse{errors.Enhanced(err).WithUserMessage("error cancelling task")}
		}
		return nil
	})
}

// answerTask runs answer on an open task of a request, then answers with the
// request's state.
func (a *ConversationAPI) answerTask(r *http.Request, answer func(m *mesh.Mesh, convo *runtime.Conversation, requestID conversation.RequestID, task conversation.RequestOutput) response) response {
	convo, requestID, resp := a.resolveRequest(r)
	if resp != nil {
		return resp
	}
	taskID, err := common.ParseID[conversation.RequestOutput](r.PathValue("task_id"))
	if err != nil {
		return notFoundResponse{"task not found"}
	}
	task, err := openTask(r.Context(), convo, requestID, taskID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "task is not open", slog.String("task_id", r.PathValue("task_id")), slog.Any("error", err))
		return errorResponse{err}
	}
	m, err := buildMeshVersion(r.Context(), a.meshProvider, convo.MeshVersionID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return errorResponse{errors.Enhanced(err).WithUserMessage("error getting mesh")}
	}
	if resp := answer(m, convo, requestID, task); resp != nil {
		return resp
	}
	request, resp := a.requestJSON(r.Context(), convo, requestID)
	if resp != nil {
		return resp
	}
	return jsonResponse{data: request}
}

func (a *ConversationAPI) handleAddResources(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}
	r.Body = http.MaxBytesReader(nil, r.Body, maxMultipartBodyBytes)
	if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing multipart form", slog.Any("error", err))
		return bodyReadProblem(err, maxMultipartBodyBytes, "the body must be a multipart form of files")
	}
	var files []*multipart.FileHeader
	for _, fieldFiles := range r.MultipartForm.File {
		files = append(files, fieldFiles...)
	}
	if len(files) == 0 {
		return parameterErrorResponse{"requestBody", "at least one file is required"}
	}
	added, resp := a.ingestFiles(r, convo, files)
	if resp != nil {
		return resp
	}
	entries := make([]map[string]any, 0, len(added))
	for _, addedResource := range added {
		entries = append(entries, resourceJSON(addedResource))
	}
	return createdResponse{data: map[string]any{"resources": entries}}
}

func (a *ConversationAPI) handleListResources(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}
	resources, err := convo.Resources(r.Context())
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error reading conversation resources", slog.Any("error", err))
		return errorResponse{errors.Enhanced(err).WithUserMessage("error reading conversation resources")}
	}
	entries := make([]map[string]any, 0, len(resources))
	for _, r := range resources {
		entries = append(entries, resourceJSON(r))
	}
	return jsonResponse{data: map[string]any{"resources": entries}}
}

// resourceJSON is one resource of a conversation. Its reference is the value an
// input puts wherever it refers to the resource.
func resourceJSON(handle resource.Handle) map[string]any {
	summary := handle.Resource().Summary()
	entry := map[string]any{
		"reference":   serializable.JsonMarshaller{Value: resource.Reference(handle.ID())},
		"kind":        summary.Kind,
		"name":        summary.Name,
		"description": summary.Description,
		"mime_type":   summary.MediaType,
		"user_only":   handle.Resource().UserOnly(),
	}
	if summary.Kind == resource.KindReadResult {
		entry["of"] = serializable.JsonMarshaller{Value: resource.Reference(summary.Of)}
	}
	return entry
}

// handleGetResourceContent returns the content of a resource whose content
// mesh has, a resource only for the user among them. A resource only a server
// has the content of is refused: the API never asks a server for it.
func (a *ConversationAPI) handleGetResourceContent(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}
	found, err := convo.ResourcesByHandle(r.Context(), r.PathValue("handle"))
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error reading conversation resources", slog.Any("error", err))
		return errorResponse{errors.Enhanced(err).WithUserMessage("error reading conversation resources")}
	}
	if len(found) == 0 {
		return notFoundResponse{"the conversation has no resource " + r.PathValue("handle")}
	}
	requested := found[0]
	opener, ok := requested.Resource().(resource.Opener)
	if !ok {
		return conflictResponse{"the content of resource " + requested.ID() + " is not readable"}
	}
	// The content is written after the transaction ends, which cancels its
	// context, so it is opened without that cancellation. Content held in the
	// database is read now, in the transaction. A client that goes away
	// still stops it: the write fails and the content is closed.
	rc, err := opener.Open(context.WithoutCancel(r.Context()))
	if errors.Is(err, resource.ErrContentNotFound) {
		return notFoundResponse{"the content of resource " + requested.ID() + " is no longer available"}
	}
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error reading resource content", slog.Any("error", err))
		return errorResponse{errors.Enhanced(err).WithUserMessage("error reading resource content")}
	}
	summary := requested.Resource().Summary()
	return contentResponse{name: cmp.Or(summary.Name, requested.ID()), mediaType: summary.MediaType, size: summary.Size, body: rc}
}

// invalidInputReferences returns the references of a checked input that name
// no resource of this conversation. A handle is a capability, so one of
// another conversation is invalid, and so is a reference of any other type,
// such as an attachment alias for a file the request did not attach.
func invalidInputReferences(ctx context.Context, convo conversation.Conversation, input serializable.VMap) ([]serializable.VReference, error) {
	resources, err := convo.ResourcesByHandle(ctx, model.ResourceHandles(input)...)
	if err != nil {
		return nil, err
	}
	handles := make(map[string]bool, len(resources))
	for _, existing := range resources {
		handles[existing.ID()] = true
	}

	var invalidRefs []serializable.VReference
	transform := serializable.TransformEncoder{
		TransformReference: func(ref serializable.VReference) serializable.Value {
			if ref.Type() != resource.ReferenceType || !handles[ref.ID()] {
				invalidRefs = append(invalidRefs, ref)
			}
			return ref
		},
	}
	input.Encode(&transform)
	return invalidRefs, nil
}

// withAttachmentsAsResources rewrites each object of a raw input that is
// exactly {"$ref":"attachment://<name>"}, for a file this request attached,
// to {"$ref":"resource://<handle>"} of the resource the file became. The
// objects stay plain data: the input's type decides which are references. An
// object that names a file the request did not attach is left as it was.
func withAttachmentsAsResources(value serializable.Value, attachmentHandles map[string]string) serializable.Value {
	if len(attachmentHandles) == 0 {
		return value
	}
	switch v := value.(type) {
	case serializable.VMap:
		keys := 0
		for range v.Items() {
			keys++
		}
		if text, ok := serializable.GetMapValue[serializable.VString](v, "$ref"); ok && keys == 1 {
			if name, isAlias := strings.CutPrefix(string(text), "attachment://"); isAlias {
				if handle, attached := attachmentHandles[name]; attached {
					return serializable.NewMap(serializable.ObjectProperty{Key: "$ref", Value: serializable.VString(resource.ReferenceType + "://" + handle)})
				}
			}
		}
		properties := make([]serializable.ObjectProperty, 0, keys)
		for key, item := range v.Items() {
			properties = append(properties, serializable.ObjectProperty{Key: key, Value: withAttachmentsAsResources(item, attachmentHandles)})
		}
		return serializable.NewMap(properties...)
	case serializable.VList:
		var iterErr error
		items := make([]serializable.Value, 0, v.LengthHint())
		for _, item := range v.Items(&iterErr) {
			items = append(items, withAttachmentsAsResources(item, attachmentHandles))
		}
		return serializable.NewList(items...)
	default:
		return value
	}
}

// resolveConversation finds the conversation the path names, by its ID or by
// extid= and its external ID.
func (a *ConversationAPI) resolveConversation(r *http.Request) (*runtime.Conversation, response) {
	named := r.PathValue("conversation_id")
	var convo *runtime.Conversation
	var err error
	if externalID, ok := strings.CutPrefix(named, extIDPrefix); ok {
		if problem := externalIDProblem(externalID); problem != "" {
			return nil, parameterErrorResponse{"conversation_id", "the external ID " + problem}
		}
		convo, err = a.convoStore.GetByExternalID(r.Context(), externalID)
	} else {
		convo, err = a.convoStore.Get(r.Context(), strings.TrimPrefix(named, "id="))
	}
	if err != nil {
		// An ID that does not parse names no conversation either.
		ce, invalid := errors.AsT[errors.CategorizedError](err)
		if errors.Is(err, sql.ErrNoRows) || (invalid && ce.ErrorCategory() == errors.ErrorCategoryValidation) {
			return nil, notFoundResponse{"conversation not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error loading conversation", slog.Any("error", err))
		return nil, errorResponse{err}
	}
	return convo, nil
}

// resolveRequest finds the conversation and the request of it the path names.
func (a *ConversationAPI) resolveRequest(r *http.Request) (*runtime.Conversation, conversation.RequestID, response) {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return nil, "", resp
	}
	requestID := conversation.RequestID(r.PathValue("request_id"))
	if _, err := convo.GetRequest(r.Context(), requestID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", notFoundResponse{"request not found"}
		}
		return nil, "", errorResponse{err}
	}
	return convo, requestID, nil
}

// resolveRequestInNewTx is resolveRequest in a short read transaction, for a
// handler that then waits or streams with none open.
func (a *ConversationAPI) resolveRequestInNewTx(r *http.Request) (*runtime.Conversation, conversation.RequestID, response) {
	var convo *runtime.Conversation
	var requestID conversation.RequestID
	var resp response
	_, err := tx.DoTx(r.Context(), a.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (struct{}, error) {
		convo, requestID, resp = a.resolveRequest(r.WithContext(ctx))
		return struct{}{}, nil
	})
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error starting transaction", slog.Any("error", err))
		return nil, "", errorResponse{errors.Enhanced(err).WithUserMessage("error starting transaction")}
	}
	return convo, requestID, resp
}

func conversationJSON(c *convdb.Conversation) map[string]any {
	m := map[string]any{
		"id":         c.ID.ExternalRepresentation(),
		"mesh":       map[string]any{"id": c.MeshID, "version_id": c.MeshVersionID},
		"tags":       tagsJSON(c.Tags),
		"created_at": c.CreatedAt,
		"updated_at": c.UpdatedAt,
	}
	if c.ExternalID.HasValue() {
		m["external_id"] = c.ExternalID.Value()
	}
	return m
}

func tagsJSON(tags []*common.Tag) []*common.Tag {
	if tags == nil {
		return []*common.Tag{}
	}
	return tags
}

// How long a caller may wait for a request to leave running. The cloud's load
// balancer closes a connection that stays silent for 60 seconds, so the cap
// stays under that.
const maxRequestWait = 50 * time.Second

// requestWait reads the wait query parameter, in seconds. A longer wait is
// shortened to maxRequestWait. No wait is zero.
func requestWait(r *http.Request) (time.Duration, response) {
	value := r.URL.Query().Get("wait")
	if value == "" {
		return 0, nil
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 0 {
		return 0, parameterErrorResponse{"wait", "wait must be a whole number of seconds, and not negative"}
	}
	return min(time.Duration(seconds)*time.Second, maxRequestWait), nil
}
