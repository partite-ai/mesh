package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	tracesvc "github.com/partite-ai/mesh/pkg/trace"
)

// TraceUploadAPI queues the traces of conversations to be sent to the cloud,
// on a mesh with cloud config. The mesh's trace uploader sends them.
type TraceUploadAPI struct {
	db      *tx.DB
	enabled bool
}

// NewTraceUploadAPI returns the API. Unless enabled, it refuses every
// request, as a mesh with local config or with CLOUD_TRACE_UPLOAD=disabled
// does.
func NewTraceUploadAPI(db *tx.DB, enabled bool) *TraceUploadAPI {
	return &TraceUploadAPI{db: db, enabled: enabled}
}

type traceUploadRequest struct {
	ConversationIDs []string `json:"conversation_ids"`
}

type traceUploadResponse struct {
	Conversations []queuedTraceUpload `json:"conversations"`
}

type queuedTraceUpload struct {
	ConversationID string `json:"conversation_id"`
	Rows           int    `json:"rows"`
}

// maxTraceUploadRequestBytes bounds the body of a request, a list of
// conversation IDs.
const maxTraceUploadRequestBytes = 1 << 20

// ServeHTTP handles POST /traces/upload. The body names the conversations
// whose traces to send, or is empty to send every trace. The response has the
// number of rows queued for each conversation.
func (a *TraceUploadAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeProblem(w, http.StatusMethodNotAllowed, "use POST", "")
		return
	}
	if !a.enabled {
		writeProblem(w, http.StatusConflict, "this mesh does not upload traces", "")
		return
	}
	var body traceUploadRequest
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTraceUploadRequestBytes)).Decode(&body)
	if err != nil && !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "invalid body: "+err.Error(), "")
		return
	}

	counts, err := tx.DoTx(r.Context(), a.db, nil, func(ctx context.Context) ([]trace.TraceUploadCount, error) {
		return tracesvc.QueueUploads(ctx, a.db, body.ConversationIDs)
	})
	if errors.Is(err, sql.ErrNoRows) {
		writeProblem(w, http.StatusNotFound, err.Error(), "conversation_ids")
		return
	}
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error queuing traces to upload", slog.Any("error", err))
		writeProblem(w, http.StatusInternalServerError, "error queuing traces to upload", "")
		return
	}

	rows := map[string]int{}
	for _, count := range counts {
		rows[count.ConversationID] = count.Rows
	}
	response := traceUploadResponse{Conversations: []queuedTraceUpload{}}
	for _, conversationID := range body.ConversationIDs {
		response.Conversations = append(response.Conversations, queuedTraceUpload{ConversationID: conversationID, Rows: rows[conversationID]})
	}
	if len(body.ConversationIDs) == 0 {
		for _, count := range counts {
			response.Conversations = append(response.Conversations, queuedTraceUpload{ConversationID: count.ConversationID, Rows: count.Rows})
		}
	}
	jsonResponse{data: response}.WriteResponse(w)
}
