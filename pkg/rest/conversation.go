package rest

import (
	"bytes"
	"context"
	"database/sql"
	"strconv"
	"unicode/utf8"

	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

type MeshProvider interface {
	GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error)
	GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*mesh.Mesh, error)
}

type ConversationAPI struct {
	db             *tx.DB
	meshProvider   MeshProvider
	convoQueries   convdb.ConversationQueries
	channelQueries convdb.NotificationChannelQueries
	convoStore     *runtime.ConversationStore
	assetStore     asset.AssetStore
	router         http.Handler
}

func NewConversationAPI(
	db *tx.DB,
	meshProvider MeshProvider,
	convoStore *runtime.ConversationStore,
	assetStore asset.AssetStore,
	convoQueries convdb.ConversationQueries,
) *ConversationAPI {
	mux := http.NewServeMux()
	a := &ConversationAPI{
		db:             db,
		meshProvider:   meshProvider,
		convoStore:     convoStore,
		assetStore:     assetStore,
		convoQueries:   convoQueries,
		channelQueries: convdb.NewNotificationChannelQueries(db),
		router:         mux,
	}

	mux.Handle("GET /conversations/{conversation_id}", a.txHandler(a.handleGetConversation, true))
	mux.Handle("GET /conversations/lookup/external-id/{external_id}", a.txHandler(a.handleGetConversationByExternalID, true))
	mux.Handle("POST /conversations/new", a.txHandler(a.handleNewConversationNoRequest, false))
	mux.Handle("GET /conversations/new/intents", a.txHandler(a.handleGetNewConversationIntents, true))
	mux.Handle("POST /conversations/new/intents/{intent_name}", a.txHandler(a.handleNewConversationWithRequest, false))

	mux.Handle("GET /conversations/{conversation_id}/intents", a.txHandler(a.handleGetConversationIntents, true))
	mux.Handle("POST /conversations/{conversation_id}/intents/{intent_name}", a.txHandler(a.handleNewConversationRequest, false))

	mux.Handle("GET /conversations/{conversation_id}/requests", a.txHandler(a.handleGetConversationRequests, true))
	mux.Handle("POST /conversations/{conversation_id}/requests/{request_id}/cancel", a.txHandler(a.handleCancelRequest, false))
	mux.Handle("POST /conversations/{conversation_id}/requests/{request_id}/tasks/{task_id}/complete", a.txHandler(a.handleCompleteRequestTask, false))

	mux.Handle("POST /conversations/{conversation_id}/assets", a.txHandler(a.handleAttachArtifactForm, false))

	mux.Handle("GET /conversations/{conversation_id}/requests/{request_id}/events", a.conversationStreamHandler(a.handleGetResponseEvents))
	mux.Handle("GET /conversations/{conversation_id}/requests/{request_id}/response", a.conversationStreamHandler(a.handleGetFinalResponse))
	mux.Handle("GET /conversations/{conversation_id}/requests/{request_id}/task", a.conversationStreamHandler(a.handleGetTask))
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
		defer done()

		resp := f(r.WithContext(ctx))
		if resp.CanCommit() {
			err := commit()
			if err != nil {
				log.LogAttrs(ctx, slog.LevelError, "error committing transaction", slog.Any("error", err))
				resp := &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error committing transaction"),
				}
				resp.WriteResponse(w)
				return
			}
		}
		resp.WriteResponse(w)
	}
}

// conversationStreamHandler resolves the conversation in a short-lived read transaction, then runs f with
// the conversation and no ambient transaction. Use it for handlers that stream or block for a long time.
func (a *ConversationAPI) conversationStreamHandler(f func(*http.Request, *runtime.Conversation) response) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var resolveResp response
		convo, err := tx.DoTx(r.Context(), a.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*runtime.Conversation, error) {
			convo, resp := a.resolveConversation(r.WithContext(ctx))
			resolveResp = resp
			return convo, nil
		})
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error starting transaction", slog.Any("error", err))
			resp := &errorResponse{
				err: errors.Enhanced(err).WithUserMessage("error starting transaction"),
			}
			resp.WriteResponse(w)
			return
		}
		if resolveResp != nil {
			resolveResp.WriteResponse(w)
			return
		}
		f(r, convo).WriteResponse(w)
	}
}

// handleNewConversationNoRequest handles creating a new conversation without an initial request.
func (a *ConversationAPI) handleNewConversationNoRequest(r *http.Request) response {
	var meshOrdinal optional.Optional[int]
	var meshLabel optional.Optional[string]
	var routeID optional.Optional[mesh.RouteID]
	var meshID optional.Optional[mesh.ID]

	if meshIDStr := mesh.ID(r.URL.Query().Get("mesh_id")); meshIDStr != "" {
		meshID = optional.Of(mesh.ID(meshIDStr))
	}

	if versionOrdinalStr := r.URL.Query().Get("version_ordinal"); versionOrdinalStr != "" {
		meshOrdinalInt, err := strconv.ParseInt(versionOrdinalStr, 10, 32)
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing version_ordinal", slog.Any("error", err))
			return &parameterErrorResponse{"version_ordinal", "invalid version_ordinal"}
		}
		meshOrdinal = optional.Of(int(meshOrdinalInt))
	}

	if versionLabelStr := r.URL.Query().Get("version_label"); versionLabelStr != "" {
		meshLabel = optional.Of(versionLabelStr)
	}

	if routeIDStr := r.URL.Query().Get("route_id"); routeIDStr != "" {
		routeID = optional.Of(mesh.RouteID(routeIDStr))
	}

	convOpts, respErr := ConversationOptionsFromHeaders(r, a.channelQueries)
	if respErr != nil {
		return respErr
	}

	resolvedMeshID, mesh, meshVersionID, err := a.meshProvider.GetMesh(r.Context(), meshID, meshOrdinal, meshLabel, routeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.Warn(r.Context(), "Mesh not found", "meshID", meshID, "meshVersionOrdinal", meshOrdinal, "meshVersionLabel", meshLabel)
			return &notFoundResponse{"Mesh not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error getting mesh"),
		}
	}

	convo, err := a.convoStore.NewConversation(r.Context(), resolvedMeshID, meshVersionID, convOpts...)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error creating conversation", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error creating conversation"),
		}
	}
	trace.Start(r.Context(), convo.ID(), string(meshVersionID))

	var intents []map[string]any
	for _, intent := range mesh.Intents() {
		var responses []map[string]any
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

	return &jsonResponse{data: map[string]any{
		"conversation_id": string(convo.ID()),
		"intents":         intents,
	}}
}

// handleNewConversationWithRequest handles creating a new conversation with an initial request.
func (a *ConversationAPI) handleNewConversationWithRequest(r *http.Request) response {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json"
	}

	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing content type", slog.Any("error", err))
		return unsupportedMediaTypeResponse{}
	}

	var meshID optional.Optional[mesh.ID]
	var meshOrdinal optional.Optional[int]
	var meshLabel optional.Optional[string]
	var routeID optional.Optional[mesh.RouteID]

	if meshIDStr := r.URL.Query().Get("mesh_id"); meshIDStr != "" {
		meshID = optional.Of(mesh.ID(meshIDStr))
	}

	if versionOrdinalStr := r.URL.Query().Get("version_ordinal"); versionOrdinalStr != "" {
		meshOrdinalInt, err := strconv.ParseInt(versionOrdinalStr, 10, 32)
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing version_ordinal", slog.Any("error", err))
			return &parameterErrorResponse{"version_ordinal", "invalid version_ordinal"}
		}
		meshOrdinal = optional.Of(int(meshOrdinalInt))
	}

	if versionLabelStr := r.URL.Query().Get("version_label"); versionLabelStr != "" {
		meshLabel = optional.Of(versionLabelStr)
	}

	if routeIDStr := r.URL.Query().Get("route_id"); routeIDStr != "" {
		routeID = optional.Of(mesh.RouteID(routeIDStr))
	}

	convOpts, respErr := ConversationOptionsFromHeaders(r, a.channelQueries)
	if respErr != nil {
		return respErr
	}
	reqOpts, respErr := RequestOptionsFromHeaders(r)
	if respErr != nil {
		return respErr
	}

	resolvedMeshID, mesh, meshVersionID, err := a.meshProvider.GetMesh(r.Context(), meshID, meshOrdinal, meshLabel, routeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.Warn(r.Context(), "Mesh not found", "meshID", meshID, "meshVersionOrdinal", meshOrdinal, "meshVersionLabel", meshLabel)
			return &notFoundResponse{"Mesh not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return &errorResponse{err}
	}

	inputName := r.PathValue("intent_name")
	if inputName == "" {
		log.LogAttrs(r.Context(), slog.LevelInfo, "missing intent_name")
		return &parameterErrorResponse{"intent_name", "intent_name is required"}
	}

	intentFound := false
	for _, intent := range mesh.Intents() {
		if intent.Name == inputName {
			intentFound = true
			break
		}
	}

	if !intentFound {
		log.LogAttrs(r.Context(), slog.LevelInfo, "intent not found", slog.Any("intent_name", inputName))
		return &parameterErrorResponse{"intent_name", "intent_name is invalid"}
	}

	convo, err := a.convoStore.NewConversation(r.Context(), resolvedMeshID, meshVersionID, convOpts...)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error creating conversation", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error creating conversation"),
		}
	}
	trace.Start(r.Context(), convo.ID(), string(meshVersionID))

	switch mediaType {
	case "application/json":
		return a.addRequestToConversation(r, mesh, convo, inputName, r.Body, nil, reqOpts)
	case "multipart/form-data":
		err = r.ParseMultipartForm(1024 * 1024)
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing multipart form", slog.Any("error", err))
			return &errorResponse{
				err: errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("error parsing multipart form"),
			}
		}
		files := r.MultipartForm.File["attachments"]
		attachmentMap := make(map[string]string)
		for _, file := range files {
			contentType := file.Header.Get("content-type")
			ast, err := func() (asset.Asset, error) {
				f, err := file.Open()
				if err != nil {
					return nil, err
				}
				defer f.Close()
				return a.assetStore.StoreAsset(r.Context(), &asset.AssetInfo{
					Filename:      file.Filename,
					ContentType:   contentType,
					ExposeToModel: true,
					Size:          file.Size,
					Body:          f,
				})
			}()

			if err != nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error ingesting file", slog.Any("error", err))
				return &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error ingesting file"),
				}
			}

			added, err := convo.AddResource(r.Context(), new(asset.ResourceOf(ast)))
			if err != nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error ingesting file", slog.Any("error", err))
				return &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error ingesting file"),
				}
			}

			attachmentMap[file.Filename] = added.Handle
		}

		requests := r.MultipartForm.Value["input_message"]
		switch len(requests) {
		case 1:
			return a.addRequestToConversation(r, mesh, convo, inputName, strings.NewReader(requests[0]), attachmentMap, reqOpts)
		default:
			log.LogAttrs(r.Context(), slog.LevelInfo, "exactly one input_message part expected")
			return &parameterErrorResponse{
				parameter: "requestBody",
				message:   "exactly one input_message part expected",
			}
		}
	default:
		log.LogAttrs(r.Context(), slog.LevelInfo, "unsupported content type", slog.String("content_type", ct))
		return unsupportedMediaTypeResponse{}
	}
}

// handleGetConversationByExternalID handles looking up a conversation by external_id.
func (a *ConversationAPI) handleGetConversationByExternalID(r *http.Request) response {
	externalID, respErr := externalIDParam(r)
	if respErr != nil {
		return respErr
	}
	c, err := a.convoQueries.GetConversationByExternalID(r.Context(), externalID.Value())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.LogAttrs(r.Context(), slog.LevelInfo, "conversation not found")
			return notFoundResponse{"conversation not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error getting conversation", slog.Any("error", err))
		return errorResponse{err}
	}
	return &jsonResponse{data: conversationJSON(c)}
}

// handleGetConversation returns a conversation by ID.
func (a *ConversationAPI) handleGetConversation(r *http.Request) response {
	convoID, err := common.ParseID[convdb.Conversation](r.PathValue("conversation_id"))
	if err != nil {
		return errorResponse{err: errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation)}
	}
	c, err := a.convoQueries.GetConversation(r.Context(), convoID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.LogAttrs(r.Context(), slog.LevelInfo, "conversation not found")
			return notFoundResponse{"conversation not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error getting conversation", slog.Any("error", err))
		return errorResponse{err}
	}
	return &jsonResponse{data: conversationJSON(c)}
}

// handleGetIntents handles getting the intents associated with a mesh.
func (a *ConversationAPI) handleGetNewConversationIntents(r *http.Request) response {
	var meshID optional.Optional[mesh.ID]
	var meshOrdinal optional.Optional[int]
	var meshLabel optional.Optional[string]

	if meshIDStr := mesh.ID(r.URL.Query().Get("mesh_id")); meshIDStr != "" {
		meshID = optional.Of(mesh.ID(meshIDStr))
	}

	if versionOrdinalStr := r.URL.Query().Get("version_ordinal"); versionOrdinalStr != "" {
		meshOrdinalInt, err := strconv.ParseInt(versionOrdinalStr, 10, 32)
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing version_ordinal", slog.Any("error", err))
			return &parameterErrorResponse{"version_ordinal", "invalid version_ordinal"}
		}
		meshOrdinal = optional.Of(int(meshOrdinalInt))
	}

	if versionLabelStr := r.URL.Query().Get("version_label"); versionLabelStr != "" {
		meshLabel = optional.Of(versionLabelStr)
	}

	_, mesh, _, err := a.meshProvider.GetMesh(r.Context(), meshID, meshOrdinal, meshLabel, optional.Nil[mesh.RouteID]())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.Warn(r.Context(), "Mesh not found", "meshID", meshID, "meshVersionOrdinal", meshOrdinal, "meshVersionLabel", meshLabel)
			return &notFoundResponse{"Mesh not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error getting mesh"),
		}
	}

	var intents []map[string]any
	for _, intent := range mesh.Intents() {
		var responses []map[string]any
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

	return &jsonResponse{data: map[string]any{
		"intents": intents,
	}}
}

// handleGetConversationIntents handles getting the intents associated with a conversation.
func (a *ConversationAPI) handleGetConversationIntents(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}

	mesh, err := a.meshProvider.GetMeshVersion(r.Context(), convo.MeshVersionID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error getting mesh"),
		}
	}

	var intents []map[string]any
	for _, intent := range mesh.Intents() {
		var responses []map[string]any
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

	return &jsonResponse{data: map[string]any{
		"intents": intents,
	}}
}

// handleNewConversationRequest handles creating a new request in an existing conversation.
func (a *ConversationAPI) handleNewConversationRequest(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}

	reqOpts, resp := RequestOptionsFromHeaders(r)
	if resp != nil {
		return resp
	}

	mesh, err := a.meshProvider.GetMeshVersion(r.Context(), convo.MeshVersionID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error getting mesh"),
		}
	}

	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json"
	}

	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing content type", slog.Any("error", err))
		return unsupportedMediaTypeResponse{}
	}

	inputName := r.PathValue("intent_name")
	if inputName == "" {
		log.LogAttrs(r.Context(), slog.LevelInfo, "missing intent_name")
		return &parameterErrorResponse{"intent_name", "intent_name is required"}
	}

	intentFound := false
	for _, intent := range mesh.Intents() {
		if intent.Name == inputName {
			intentFound = true
			break
		}
	}

	if !intentFound {
		log.LogAttrs(r.Context(), slog.LevelInfo, "intent not found", slog.Any("intent_name", inputName))
		return &parameterErrorResponse{"intent_name", "intent_name is invalid"}
	}

	switch mediaType {
	case "application/json":
		return a.addRequestToConversation(r, mesh, convo, inputName, r.Body, nil, reqOpts)
	case "multipart/form-data":
		err = r.ParseMultipartForm(1024 * 1024)
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing multipart form", slog.Any("error", err))
			return &errorResponse{
				err: errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("error parsing multipart form"),
			}
		}
		files := r.MultipartForm.File["attachments"]
		attachmentMap := make(map[string]string)
		for _, file := range files {
			contentType := file.Header.Get("content-type")
			ast, err := func() (asset.Asset, error) {
				f, err := file.Open()
				if err != nil {
					return nil, err
				}
				defer f.Close()
				return a.assetStore.StoreAsset(r.Context(), &asset.AssetInfo{
					Filename:      file.Filename,
					ContentType:   contentType,
					ExposeToModel: true,
					Size:          file.Size,
					Body:          f,
				})
			}()

			if err != nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error ingesting file", slog.Any("error", err))
				return &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error ingesting file"),
				}
			}

			added, err := convo.AddResource(r.Context(), new(asset.ResourceOf(ast)))
			if err != nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error ingesting file", slog.Any("error", err))
				return &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error ingesting file"),
				}
			}

			attachmentMap[file.Filename] = added.Handle
		}

		requests := r.MultipartForm.Value["input_message"]
		switch len(requests) {
		case 1:
			return a.addRequestToConversation(r, mesh, convo, inputName, strings.NewReader(requests[0]), attachmentMap, reqOpts)
		default:
			log.LogAttrs(r.Context(), slog.LevelInfo, "exactly one input_message part expected")
			return &parameterErrorResponse{
				parameter: "requestBody",
				message:   "exactly one input_message part expected",
			}
		}
	default:
		log.LogAttrs(r.Context(), slog.LevelInfo, "unsupported content type", slog.String("content_type", ct))
		return unsupportedMediaTypeResponse{}
	}
}

func (a *ConversationAPI) handleGetConversationRequests(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}

	requests, err := convo.GetRequests(r.Context())
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting conversation requests", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error getting conversation requests"),
		}
	}

	translatedRequests := make([]map[string]any, 0, len(requests))
	for _, req := range requests {
		var status string
		switch req.Status {
		case convdb.ConversationRequestStatusActive:
			status = "active"
		case convdb.ConversationRequestStatusCancelled:
			status = "cancelled"
		case convdb.ConversationRequestComplete:
			status = "complete"
		}

		events := make([]map[string]any, 0)
		outputs := convo.GetRequestOutputs(r.Context(), conversation.RequestID(req.ID.ExternalRepresentation()), conversation.GetRequestOutputsOptionNonBlocking{})
		for output, err := range outputs {
			if err != nil {
				return &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error getting request outputs"),
				}
			}

			events = append(events, requestOutputJSON(output))
		}
		translatedRequests = append(translatedRequests, map[string]any{
			"request_id":    req.ID.ExternalRepresentation(),
			"input_message": serializable.JsonMarshaller{Value: req.Request},
			"status":        status,
			"tags":          tagsJSON(req.Tags),
			"events":        events,
		})
	}

	return jsonResponse{
		data: map[string]any{
			"requests": translatedRequests,
		},
	}
}

// handleCancelRequest handles cancelling an ongoing request in a conversation.
func (a *ConversationAPI) handleCancelRequest(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}

	reqID := conversation.RequestID(r.PathValue("request_id"))

	err := convo.UpdateRequest(r.Context(), reqID, func(ctx context.Context, req conversation.Request) error {
		return req.Cancel(ctx)
	})
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error cancelling request", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error cancelling request"),
		}
	}

	return acceptedResponse{}
}

// handleCompleteRequestTask handles completing a task within a conversation request.
func (a *ConversationAPI) handleCompleteRequestTask(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}

	reqID := conversation.RequestID(r.PathValue("request_id"))
	taskID := r.PathValue("task_id")

	mesh, err := a.meshProvider.GetMeshVersion(r.Context(), convo.MeshVersionID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error getting mesh", slog.Any("error", err))
		return errorResponse{err}
	}

	replyToOutputID, err := common.ParseID[conversation.RequestOutput](taskID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing task_id", slog.Any("error", err))
		return &parameterErrorResponse{"task_id", "invalid task_id"}
	}

	replyToOutput, err := convo.GetRequestOutput(r.Context(), reqID, replyToOutputID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.Warn(r.Context(), "task not found", "taskID", taskID)
			return &notFoundResponse{"Task not found"}
		}
	}

	output, err := serializable.ReadJSON(r.Body)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error decoding output", slog.Any("error", err))
		return &parameterErrorResponse{"requestBody", "invalid output"}
	}

	dataMap, ok := replyToOutput.Data.(serializable.VMap)
	if !ok {
		log.LogAttrs(r.Context(), slog.LevelInfo, "task output is not a data map", slog.String("taskID", taskID))
		return &parameterErrorResponse{"task_id", "not a task output"}
	}
	schemaValue, ok := dataMap.Get("output_schema")
	if !ok || schemaValue == nil {
		log.LogAttrs(r.Context(), slog.LevelError, "task output missing output_schema", slog.String("taskID", taskID))
		return &errorResponse{err: errors.Enhanced(errors.New("task output missing output schema")).WithUserMessage("internal error reading task output schema")}
	}
	var buf bytes.Buffer
	if err := serializable.WriteJSON(&buf, schemaValue); err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error serializing stored output schema", slog.Any("error", err))
		return &errorResponse{err: errors.Enhanced(err).WithUserMessage("internal error reading task output schema")}
	}
	outputType, err := serializable.TypeFromJsonSchema(&buf)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error reconstructing output type", slog.Any("error", err))
		return &errorResponse{err: errors.Enhanced(err).WithUserMessage("internal error reading task output schema")}
	}
	validated, err := outputType.Validate(output)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "task output failed schema validation", slog.Any("error", err))
		return &parameterErrorResponse{"requestBody", err.Error()}
	}
	output = validated

	err = convo.UpdateRequest(r.Context(), reqID, func(ctx context.Context, req conversation.Request) error {
		return req.AddTaskResponse(ctx, output, conversation.RequestOutputID(replyToOutputID))
	})
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error storing task output", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error storing task output"),
		}
	}

	err = mesh.Resume(r.Context(), convo, replyToOutput.ResumeToken, &externaltool.CallResponse{
		Output: []any{output},
	})

	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error resuming conversation", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error resuming conversation"),
		}
	}

	return acceptedResponse{}
}

func (a *ConversationAPI) handleAttachArtifactForm(r *http.Request) response {
	convo, resp := a.resolveConversation(r)
	if resp != nil {
		return resp
	}

	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}

	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing content type", slog.Any("error", err))
		return unsupportedMediaTypeResponse{}
	}

	switch mt {
	case "multipart/form-data":
		err = r.ParseMultipartForm(1024 * 1024)
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing multipart form", slog.Any("error", err))
			return &parameterErrorResponse{
				parameter: "requestBody",
				message:   "error parsing multipart form",
			}
		}

		files := r.MultipartForm.File["attachments"]
		if len(files) == 0 {
			log.LogAttrs(r.Context(), slog.LevelInfo, "missing attachments")
			return &parameterErrorResponse{
				parameter: "attachments",
				message:   "at least one attachment is required",
			}
		}

		createdAttachments := make([]serializable.Value, 0, len(files))
		for _, file := range files {
			contentType := file.Header.Get("content-type")
			ast, err := func() (asset.Asset, error) {
				f, err := file.Open()
				if err != nil {
					return nil, err
				}
				defer f.Close()
				return a.assetStore.StoreAsset(r.Context(), &asset.AssetInfo{
					Filename:      file.Filename,
					ContentType:   contentType,
					ExposeToModel: true,
					Size:          file.Size,
					Body:          f,
				})
			}()

			if err != nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error ingesting file", slog.Any("error", err))
				return &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error ingesting file"),
				}
			}

			added, err := convo.AddResource(r.Context(), new(asset.ResourceOf(ast)))
			if err != nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error ingesting file", slog.Any("error", err))
				return &errorResponse{
					err: errors.Enhanced(err).WithUserMessage("error ingesting file"),
				}
			}

			createdAttachments = append(createdAttachments, serializable.NewMap(
				serializable.ObjectProperty{
					Key:   "reference_url",
					Value: resource.Reference(added.Handle),
				},
				serializable.ObjectProperty{
					Key:   "filename",
					Value: serializable.VString(ast.Filename()),
				},
			))
		}

		return serializableResponse{
			data: serializable.NewMap(
				serializable.ObjectProperty{
					Key:   "attachments",
					Value: serializable.NewList(createdAttachments...),
				},
			),
		}
	default:
		return unsupportedMediaTypeResponse{}
	}
}

func (a *ConversationAPI) handleGetResponseEvents(r *http.Request, convo *runtime.Conversation) response {
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		ct = "text/event-stream"
	}

	jsonLines := false
	switch ct {
	case "text/event-stream":
		// supported
	case "application/x-ndjson", "application/jsonl":
		jsonLines = true
	default:
		log.LogAttrs(r.Context(), slog.LevelInfo, "unsupported content type", slog.String("content_type", ct))
		return unsupportedMediaTypeResponse{}
	}

	opts := []conversation.GetRequestOutputsOption{runtime.LoadInNewTx(a.db)}
	lastEventID := r.Header.Get("Last-Event-ID")
	if lastEventID != "" {
		after, err := common.ParseID[conversation.RequestOutput](lastEventID)
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing Last-Event-ID", slog.Any("error", err))
			return &parameterErrorResponse{"Last-Event-ID", "error parsing Last-Event-ID"}
		}
		opts = append(opts, conversation.GetRequestOutputsOptionAfter{After: after})
	}

	return funcResponse(func(w http.ResponseWriter) {
		rc := http.NewResponseController(w)
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusOK)

		var ew streamEventWriter
		if jsonLines {
			ew = newJSONLEventWriter(w)
		} else {
			ew = newSSEEventWriter(r.Context(), w, rc)
		}
		defer ew.Close()

		for output, err := range convo.GetRequestOutputs(r.Context(), conversation.RequestID(r.PathValue("request_id")), opts...) {
			if err != nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error sending response stream", slog.Any("error", err))
				ew.WriteError("error reading stream")
				return
			}

			if err := ew.WriteEvent(output.ID.ExternalRepresentation(), "message", requestOutputJSON(output)); err != nil {
				// Debug because this is likely a client disconnect.
				log.LogAttrs(r.Context(), slog.LevelDebug, "error writing event", slog.Any("error", err))
				return
			}
			rc.Flush()
		}
	})
}

// requestOutputJSON serializes one request output. The per-request events
// endpoint and the notification channel endpoint both use this shape.
func requestOutputJSON(output conversation.RequestOutput) map[string]any {
	m := map[string]any{
		"id":   output.ID.ExternalRepresentation(),
		"type": output.OutputType,
		"data": serializable.JsonMarshaller{Value: output.Data},
	}
	if output.InReplyTo.HasValue() {
		m["in_reply_to"] = output.InReplyTo.Value().ExternalRepresentation()
	}
	return m
}

func (a *ConversationAPI) handleGetFinalResponse(r *http.Request, convo *runtime.Conversation) response {
	respItr := convo.GetRequestOutputs(r.Context(), conversation.RequestID(r.PathValue("request_id")), runtime.LoadInNewTx(a.db))
	for output, err := range respItr {
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error getting response", slog.Any("error", err))
			return &errorResponse{
				err: errors.Enhanced(err).WithUserMessage("error getting response"),
			}
		}

		if output.OutputType == conversation.RequestOutputTypeError {
			errorJson, _ := serializable.AppendJSON(nil, output.Data)
			return &errorResponse{
				err: errors.Enhanced(
					errors.New(string(errorJson)),
				).WithCategory(errors.ErrorCategoryConflict),
			}
		}

		if output.OutputType == conversation.RequestOutputTypeCancelled {
			return &errorResponse{
				err: errors.Enhanced(
					errors.New("request was cancelled"),
				).WithCategory(errors.ErrorCategoryConflict),
			}
		}

		if output.OutputType == conversation.RequestOutputTypeResponse {
			return serializableResponse{data: output.Data}
		}
	}

	return &errorResponse{
		err: errors.Enhanced(
			errors.New("no final response found for request"),
		).WithUserMessage("no final response found for request"),
	}
}

func (a *ConversationAPI) handleGetTask(r *http.Request, convo *runtime.Conversation) response {
	// First scan for already stored tasks, and return the last one if it exists.
	respItr := convo.GetRequestOutputs(r.Context(), conversation.RequestID(r.PathValue("request_id")), conversation.GetRequestOutputsOptionNonBlocking{}, runtime.LoadInNewTx(a.db))
	var lastTask conversation.RequestOutput
	isDone := false
	for output, err := range respItr {
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error getting response", slog.Any("error", err))
			return &errorResponse{
				err: errors.Enhanced(err).WithUserMessage("error getting response"),
			}
		}
		switch output.OutputType {
		case conversation.RequestOutputTypeResponse, conversation.RequestOutputTypeError, conversation.RequestOutputTypeCancelled:
			isDone = true
		case conversation.RequestOutputTypeTask:
			lastTask = output
		case conversation.RequestOutputTypeTaskResponse:
			if output.InReplyTo.HasValue() && lastTask.ID == output.InReplyTo.Value() {
				lastTask = conversation.RequestOutput{}
			}
		}
	}

	if !isDone && lastTask.OutputType == conversation.RequestOutputTypeTask {
		responseData := serializable.NewMap(
			serializable.ObjectProperty{
				Key:   "data",
				Value: lastTask.Data,
			},
			serializable.ObjectProperty{
				Key:   "task_id",
				Value: serializable.VString(lastTask.ID.ExternalRepresentation()),
			},
		)
		return serializableResponse{data: responseData}
	}

	if isDone {
		return errorResponse{
			err: errors.Enhanced(errors.New("request is already completed")).WithCategory(errors.ErrorCategoryConflict),
		}
	}

	// No tasks exist, and the request is not done, so we need to wait for a task to be created.
	respItr = convo.GetRequestOutputs(r.Context(), conversation.RequestID(r.PathValue("request_id")), runtime.LoadInNewTx(a.db))
	for output, err := range respItr {
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error getting response", slog.Any("error", err))
			return &errorResponse{
				err: errors.Enhanced(err).WithUserMessage("error getting response"),
			}
		}
		switch output.OutputType {
		case conversation.RequestOutputTypeTask:
			responseData := serializable.NewMap(
				serializable.ObjectProperty{
					Key:   "data",
					Value: output.Data,
				},
				serializable.ObjectProperty{
					Key:   "task_id",
					Value: serializable.VString(output.ID.ExternalRepresentation()),
				},
			)
			return serializableResponse{data: responseData}
		}
	}

	// If we reach here, it means the request is already completed and no task was created.
	return errorResponse{
		err: errors.Enhanced(errors.New("request is already completed")).WithCategory(errors.ErrorCategoryConflict),
	}
}

func (a *ConversationAPI) addRequestToConversation(
	r *http.Request,
	mesh *mesh.Mesh,
	convo conversation.Conversation,
	inputName string,
	body io.Reader,
	attachmentMap map[string]string,
	opts []conversation.RequestOption,
) response {
	message, err := serializable.ReadJSON(body)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error decoding message", slog.Any("error", err))
		return &parameterErrorResponse{parameter: "input_message", message: "error decoding input message"}
	}

	mm, ok := message.(serializable.VMap)
	if !ok {
		log.LogAttrs(r.Context(), slog.LevelInfo, "message must be a map")
		return &parameterErrorResponse{parameter: "input_message", message: "input message must be a map"}
	}

	// A message may refer to a file attached with it, by its name, and to a
	// resource of this conversation, by its handle. A handle is a capability,
	// so one that names no resource of this conversation is refused.
	resources, err := convo.Resources(r.Context())
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error reading conversation resources", slog.Any("error", err))
		return &errorResponse{err: err}
	}
	handles := make(map[string]bool, len(resources))
	for _, held := range resources {
		handles[held.Handle] = true
	}

	var invalidRefs []serializable.VReference
	transform := serializable.TransformEncoder{
		TransformReference: func(ref serializable.VReference) serializable.Value {
			switch ref.Type() {
			case "attachment":
				if handle, ok := attachmentMap[ref.ID()]; ok {
					return resource.Reference(handle)
				}
				invalidRefs = append(invalidRefs, ref)
			case resource.ReferenceType:
				if !handles[ref.ID()] {
					invalidRefs = append(invalidRefs, ref)
				}
			default:
				invalidRefs = append(invalidRefs, ref)
			}
			return ref
		},
	}
	mm.Encode(&transform)
	mm = transform.Result.(serializable.VMap)

	if len(invalidRefs) > 0 {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid references in message", slog.Any("invalid_refs", invalidRefs))
		return &parameterErrorResponse{
			parameter: "input_message",
			message:   "message contains invalid references",
		}
	}

	requestID, err := mesh.Request(r.Context(), convo, inputName, mm, opts...)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error processing mesh request", slog.Any("error", err))
		return errorResponse{err}
	}

	return &jsonResponse{data: map[string]string{"conversation_id": string(convo.ID()), "request_id": string(requestID)}}
}

func (a *ConversationAPI) resolveConversation(r *http.Request) (*runtime.Conversation, response) {
	convo, err := a.convoStore.Get(r.Context(), r.PathValue("conversation_id"))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.LogAttrs(r.Context(), slog.LevelInfo, "conversation not found")
			return nil, notFoundResponse{"conversation not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error loading conversation", slog.Any("error", err))
		return nil, errorResponse{err}
	}

	if convo == nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "conversation not found")
		return nil, notFoundResponse{"conversation not found"}
	}

	return convo, nil
}

func conversationJSON(c *convdb.Conversation) map[string]any {
	m := map[string]any{
		"conversation_id": c.ID.ExternalRepresentation(),
		"mesh_id":         c.MeshID,
		"mesh_version_id": c.MeshVersionID,
		"tags":            tagsJSON(c.Tags),
		"created_at":      c.CreatedAt,
		"updated_at":      c.UpdatedAt,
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

func externalIDParam(r *http.Request) (optional.Optional[string], response) {
	externalID := r.PathValue("external_id")
	if externalID == "" {
		log.LogAttrs(r.Context(), slog.LevelInfo, "empty external_id")
		return optional.Uninitialized[string](), &parameterErrorResponse{"external_id", "external_id must not be empty"}
	}
	if len(externalID) > 255 {
		log.LogAttrs(r.Context(), slog.LevelInfo, "external_id too long", slog.Int("bytes", len(externalID)))
		return optional.Uninitialized[string](), &parameterErrorResponse{"external_id", "external_id must be at most 255 bytes"}
	}
	if !utf8.ValidString(externalID) {
		log.LogAttrs(r.Context(), slog.LevelInfo, "external_id is not valid UTF-8")
		return optional.Uninitialized[string](), &parameterErrorResponse{"external_id", "external_id must be valid UTF-8"}
	}
	return optional.Of(externalID), nil
}
