package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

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
	QueuedRows int64 `json:"queued_rows"`
	// UntracedConversations are the conversations named that have no trace.
	UntracedConversations []string `json:"untraced_conversations,omitempty"`
}

// maxTraceUploadRequestBytes bounds the body of a request, a list of
// conversation IDs.
const maxTraceUploadRequestBytes = 1 << 20

// ServeHTTP handles POST /traces/upload. The body names the conversations
// whose traces to send, or is empty to send every trace. The response has the
// number of rows queued, and the conversations named that have no trace.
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

	response, err := tx.DoTx(r.Context(), a.db, nil, func(ctx context.Context) (traceUploadResponse, error) {
		queued, untraced, err := tracesvc.QueueUploads(ctx, a.db, body.ConversationIDs)
		return traceUploadResponse{QueuedRows: queued, UntracedConversations: untraced}, err
	})
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error queuing traces to upload", slog.Any("error", err))
		writeProblem(w, http.StatusInternalServerError, "error queuing traces to upload", "")
		return
	}
	jsonResponse{data: response}.WriteResponse(w)
}
