package webhook

import (
	"log/slog"
	"net/http"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type SimpleRequestHandler struct {
	maxBodySize int64
}

func NewSimpleRequestHandler(maxBodySize int64) *SimpleRequestHandler {
	return &SimpleRequestHandler{
		maxBodySize: maxBodySize,
	}
}

// HandleRequest processes a webhook request
func (rh *SimpleRequestHandler) HandleRequest(w http.ResponseWriter, request *http.Request, invokeWebhook func(serializable.Value) (conversation.Conversation, conversation.RequestID, error)) {
	bodyReader := http.MaxBytesReader(w, request.Body, rh.maxBodySize)
	defer bodyReader.Close()

	body, err := serializable.ReadJSON(bodyReader)
	if err != nil {
		log.LogAttrs(request.Context(), slog.LevelError, "error reading request body", slog.Any("error", err))
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	_, _, err = invokeWebhook(body)
	if err != nil {
		log.LogAttrs(request.Context(), slog.LevelError, "error invoking webhook", slog.Any("error", err))
		http.Error(w, "Error processing webhook", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
}
