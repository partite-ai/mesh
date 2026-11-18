package rest

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"time"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// The statuses of a request, as the API reports them.
const (
	requestStatusRunning   = "running"
	requestStatusWaiting   = "waiting"
	requestStatusCompleted = "completed"
	requestStatusFailed    = "failed"
	requestStatusCancelled = "cancelled"
)

// requestRepresentation is a request as the API reports it: its input and
// tags, and what its outputs so far say about it. A request is waiting while
// a task of it is open, and running while it is neither waiting nor ended.
func requestRepresentation(req *convdb.ConversationRequest, outputs []conversation.RequestOutput) map[string]any {
	m := map[string]any{
		"id":         req.ID.ExternalRepresentation(),
		"input":      serializable.JsonMarshaller{Value: req.Request},
		"tags":       tagsJSON(req.Tags),
		"created_at": req.CreatedAt,
	}

	var openTasks []conversation.RequestOutput
	status := requestStatusRunning
	for _, output := range outputs {
		switch output.OutputType {
		case conversation.RequestOutputTypeTask:
			openTasks = append(openTasks, output)
		case conversation.RequestOutputTypeTaskResponse:
			for i, task := range openTasks {
				if output.InReplyTo.HasValue() && output.InReplyTo.Value() == task.ID {
					openTasks = append(openTasks[:i], openTasks[i+1:]...)
					break
				}
			}
		case conversation.RequestOutputTypeResponse:
			status = requestStatusCompleted
			m["response"] = serializable.JsonMarshaller{Value: output.Data}
		case conversation.RequestOutputTypeError:
			status = requestStatusFailed
			m["error"] = outputText(output.Data)
		case conversation.RequestOutputTypeCancelled:
			status = requestStatusCancelled
		}
	}
	if status == requestStatusRunning && len(openTasks) > 0 {
		status = requestStatusWaiting
		tasks := make([]map[string]any, 0, len(openTasks))
		for _, task := range openTasks {
			tasks = append(tasks, taskJSON(task))
		}
		m["tasks"] = tasks
	}
	m["status"] = status
	return m
}

// taskJSON is an open task: its ID and its data.
func taskJSON(task conversation.RequestOutput) map[string]any {
	m := taskDataJSON(task.Data)
	m["id"] = task.ID.ExternalRepresentation()
	return m
}

// taskDataJSON is what a task holds: its kind, the schema of what completes
// it, and its details under the name of its kind.
func taskDataJSON(data serializable.Value) map[string]any {
	task := conversation.ReadTaskData(data)
	return map[string]any{
		"kind":            task.Kind,
		"response_schema": serializable.JsonMarshaller{Value: task.ResponseSchema},
		task.Kind:         serializable.JsonMarshaller{Value: task.Details},
	}
}

// outputText is an output's data as text: the string it holds, or its JSON.
func outputText(data serializable.Value) string {
	if text, ok := data.(serializable.VString); ok {
		return string(text)
	}
	encoded, _ := serializable.AppendRawJSON(nil, data)
	return string(encoded)
}

// requestStatus reports the status the outputs so far give a request.
func requestStatus(outputs []conversation.RequestOutput) string {
	return requestRepresentation(&convdb.ConversationRequest{}, outputs)["status"].(string)
}

// readOutputs reads a request's outputs so far, in the transaction of ctx.
func readOutputs(ctx context.Context, convo *runtime.Conversation, requestID conversation.RequestID, opts ...conversation.GetRequestOutputsOption) ([]conversation.RequestOutput, error) {
	var outputs []conversation.RequestOutput
	opts = append(opts, conversation.GetRequestOutputsOptionNonBlocking{})
	for output, err := range convo.GetRequestOutputs(ctx, requestID, opts...) {
		if err != nil {
			return nil, err
		}
		outputs = append(outputs, output)
	}
	return outputs, nil
}

// requestJSON is a request's representation, read in the transaction of ctx.
func (a *ConversationAPI) requestJSON(ctx context.Context, convo *runtime.Conversation, requestID conversation.RequestID) (map[string]any, response) {
	req, err := convo.GetRequest(ctx, requestID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFoundResponse{"request not found"}
		}
		return nil, errorResponse{err}
	}
	outputs, err := readOutputs(ctx, convo, requestID)
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error reading request outputs", slog.Any("error", err))
		return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error reading request outputs")}
	}
	return requestRepresentation(req, outputs), nil
}

// waitForRequest returns a request's representation once it leaves running,
// or when wait ends, whichever comes first. It holds no transaction while it
// waits.
func (a *ConversationAPI) waitForRequest(ctx context.Context, convo *runtime.Conversation, requestID conversation.RequestID, wait time.Duration) (map[string]any, response) {
	var req *convdb.ConversationRequest
	var outputs []conversation.RequestOutput
	_, err := tx.DoTx(ctx, a.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (struct{}, error) {
		var err error
		if req, err = convo.GetRequest(ctx, requestID); err != nil {
			return struct{}{}, err
		}
		outputs, err = readOutputs(ctx, convo, requestID)
		return struct{}{}, err
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFoundResponse{"request not found"}
		}
		log.LogAttrs(ctx, slog.LevelError, "error reading request", slog.Any("error", err))
		return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error reading request")}
	}

	if wait > 0 && requestStatus(outputs) == requestStatusRunning {
		waitCtx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		opts := []conversation.GetRequestOutputsOption{runtime.LoadInNewTx(a.db)}
		if len(outputs) > 0 {
			opts = append(opts, conversation.GetRequestOutputsOptionAfter{After: outputs[len(outputs)-1].ID})
		}
		for output, err := range convo.GetRequestOutputs(waitCtx, requestID, opts...) {
			if err != nil {
				if waitCtx.Err() != nil && ctx.Err() == nil {
					break
				}
				if errors.Is(err, sql.ErrNoRows) {
					return nil, notFoundResponse{"request not found"}
				}
				log.LogAttrs(ctx, slog.LevelError, "error waiting for request", slog.Any("error", err))
				return nil, errorResponse{errors.Enhanced(err).WithUserMessage("error waiting for request")}
			}
			outputs = append(outputs, output)
			if requestStatus(outputs) != requestStatusRunning {
				break
			}
		}
	}
	return requestRepresentation(req, outputs), nil
}

// streamRequestEvents writes a request's events: a started event naming the
// conversation and the request, then the stored events after after, live
// until the request ends. The started event has no event ID, so it never moves
// where a resumed stream starts.
func (a *ConversationAPI) streamRequestEvents(w http.ResponseWriter, r *http.Request, convo *runtime.Conversation, requestID conversation.RequestID, mediaType string, status int, after optional.Optional[conversation.RequestOutputID]) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", mediaType)
	w.Header().Add("Vary", "Accept")
	w.WriteHeader(status)

	var ew streamEventWriter
	if mediaType == "text/event-stream" {
		ew = newSSEEventWriter(r.Context(), w, rc)
	} else {
		ew = newJSONLEventWriter(r.Context(), w, rc)
	}
	defer ew.Close()

	started := map[string]any{"type": "started", "conversation_id": convo.ID(), "request_id": string(requestID)}
	if err := ew.WriteEvent("", "started", started); err != nil {
		return
	}
	ew.Flush()

	opts := []conversation.GetRequestOutputsOption{runtime.LoadInNewTx(a.db)}
	if after.HasValue() {
		opts = append(opts, conversation.GetRequestOutputsOptionAfter{After: after.Value()})
	}
	for output, err := range convo.GetRequestOutputs(r.Context(), requestID, opts...) {
		if err != nil {
			log.LogAttrs(r.Context(), slog.LevelError, "error reading request events", slog.Any("error", err))
			_ = ew.WriteEvent("", "server_error", map[string]any{"type": "server_error", "error": "error reading the request's events"})
			return
		}
		if err := ew.WriteEvent(output.ID.ExternalRepresentation(), requestEventName(output.OutputType), requestOutputJSON(output)); err != nil {
			// Debug because this is likely a client disconnect.
			log.LogAttrs(r.Context(), slog.LevelDebug, "error writing event", slog.Any("error", err))
			return
		}
		ew.Flush()
	}
}

// requestEventName is the SSE event name of a request output: its type, except
// that an error is request_error, because a browser's EventSource also fires
// error when the connection fails.
func requestEventName(outputType conversation.RequestOutputType) string {
	if outputType == conversation.RequestOutputTypeError {
		return "request_error"
	}
	return string(outputType)
}

// requestOutputJSON serializes one request output. The request events and the
// notification channel events both use this shape.
func requestOutputJSON(output conversation.RequestOutput) map[string]any {
	m := map[string]any{
		"id":   output.ID.ExternalRepresentation(),
		"type": output.OutputType,
		"data": serializable.JsonMarshaller{Value: output.Data},
	}
	if output.OutputType == conversation.RequestOutputTypeTask {
		m["data"] = taskDataJSON(output.Data)
	}
	if output.InReplyTo.HasValue() {
		m["in_reply_to"] = output.InReplyTo.Value().ExternalRepresentation()
	}
	return m
}
