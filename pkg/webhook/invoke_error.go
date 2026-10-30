package webhook

import (
	"log/slog"
	"net/http"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
)

// writeInvokeError answers a webhook whose conversation could not be started.
// A body that doesn't fit the input, or anything else the caller can fix, is
// the caller's to hear about; the rest is the server's.
func writeInvokeError(w http.ResponseWriter, request *http.Request, err error) {
	if retryLater, ok := errors.AsT[*errors.RetryLaterError](err); ok {
		log.LogAttrs(request.Context(), slog.LevelInfo, "webhook refused for now", slog.Any("error", err))
		w.Header().Set("Retry-After", retryLater.RetryAfter())
		http.Error(w, retryLater.Message, http.StatusTooManyRequests)
		return
	}

	status := http.StatusInternalServerError
	if ce, ok := errors.AsT[errors.CategorizedError](err); ok {
		switch ce.ErrorCategory() {
		case errors.ErrorCategoryValidation:
			status = http.StatusBadRequest
		case errors.ErrorCategoryNotFound:
			status = http.StatusNotFound
		case errors.ErrorCategoryConflict:
			status = http.StatusConflict
		}
	}
	if status == http.StatusInternalServerError {
		log.LogAttrs(request.Context(), slog.LevelError, "error invoking webhook", slog.Any("error", err))
		http.Error(w, "Error processing webhook", status)
		return
	}
	log.LogAttrs(request.Context(), slog.LevelInfo, "webhook refused", slog.Any("error", err))
	message := http.StatusText(status)
	if me, ok := errors.AsT[errors.ErrorWithMessage](err); ok {
		message = me.ErrorMessage()
	}
	http.Error(w, message, status)
}
