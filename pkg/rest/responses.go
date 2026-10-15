package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type response interface {
	CanCommit() bool
	WriteResponse(w http.ResponseWriter)
}

type acceptedResponse struct {
}

func (r acceptedResponse) CanCommit() bool {
	return true
}

func (r acceptedResponse) WriteResponse(w http.ResponseWriter) {
	w.WriteHeader(http.StatusAccepted)
}

type jsonResponse struct {
	data any
}

func (r jsonResponse) CanCommit() bool {
	return true
}

func (r jsonResponse) WriteResponse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(r.data)
}

type createdJSONResponse struct {
	data any
}

func (r createdJSONResponse) CanCommit() bool {
	return true
}

func (r createdJSONResponse) WriteResponse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(r.data)
}

type serializableResponse struct {
	data serializable.Value
}

func (r serializableResponse) CanCommit() bool {
	return true
}

func (r serializableResponse) WriteResponse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	serializable.WriteJSON(w, r.data)
}

type notFoundResponse struct {
	message string
}

func (r notFoundResponse) CanCommit() bool {
	return false
}

func (r notFoundResponse) WriteResponse(w http.ResponseWriter) {
	writeJsonError(w, http.StatusNotFound, map[string]string{"error": r.message})
}

type parameterErrorResponse struct {
	parameter string
	message   string
}

func (r parameterErrorResponse) CanCommit() bool {
	return false
}

func (r parameterErrorResponse) WriteResponse(w http.ResponseWriter) {
	writeJsonError(w, http.StatusBadRequest, map[string]string{"parameter": r.parameter, "error": r.message})
}

type unsupportedMediaTypeResponse struct{}

func (r unsupportedMediaTypeResponse) CanCommit() bool {
	return false
}

func (r unsupportedMediaTypeResponse) WriteResponse(w http.ResponseWriter) {
	writeJsonError(w, http.StatusUnsupportedMediaType, map[string]string{"error": "unsupported media type"})
}

type notAcceptableResponse struct{}

func (r notAcceptableResponse) CanCommit() bool {
	return false
}

func (r notAcceptableResponse) WriteResponse(w http.ResponseWriter) {
	writeJsonError(w, http.StatusNotAcceptable, map[string]string{"error": "not acceptable"})
}

// varyAcceptResponse sets Vary: Accept on a response whose format the Accept
// header picked.
type varyAcceptResponse struct {
	response
}

func (r varyAcceptResponse) WriteResponse(w http.ResponseWriter) {
	w.Header().Add("Vary", "Accept")
	r.response.WriteResponse(w)
}

type errorResponse struct {
	err error
}

func (r errorResponse) CanCommit() bool {
	return false
}

func (r errorResponse) WriteResponse(w http.ResponseWriter) {
	status := http.StatusInternalServerError
	message := "Internal Server Error"
	if ce, ok := errors.AsT[errors.CategorizedError](r.err); ok {
		switch ce.ErrorCategory() {
		case errors.ErrorCategoryValidation:
			status = http.StatusBadRequest
		case errors.ErrorCategoryConflict:
			status = http.StatusConflict
		case errors.ErrorCategoryNotFound:
			status = http.StatusNotFound
		default:
			status = http.StatusInternalServerError
		}
	}

	if me, ok := errors.AsT[errors.ErrorWithMessage](r.err); ok {
		message = me.ErrorMessage()
	}

	writeJsonError(w, status, map[string]string{"error": message})
}

// pollAgainResponse ends a wait for a request's output before there is one.
// A proxy answers 504 too when a poll outlives its idle timeout, so a client
// handles both the same way: it polls again. It has no body, since a proxy's
// 504 has a body of its own that clients can't rely on.
type pollAgainResponse struct{}

func (r pollAgainResponse) CanCommit() bool {
	return false
}

func (r pollAgainResponse) WriteResponse(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "0")
	w.WriteHeader(http.StatusGatewayTimeout)
}

type funcResponse func(w http.ResponseWriter)

func (f funcResponse) CanCommit() bool {
	return false
}

func (f funcResponse) WriteResponse(w http.ResponseWriter) {
	f(w)
}

func writeJsonError(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

type streamEventWriter interface {
	WriteEvent(id string, event string, data any) error
	WriteError(msg string)
	Flush()
	Close()
}

// sseEventWriter writes server-sent events, and pings every 15 seconds so the
// connection stays open while no events come.
//
// mu guards every write and flush of the response, the ping's included. Once
// Close returns, nothing writes to or flushes the response, because net/http
// finishes it when the handler returns.
type sseEventWriter struct {
	mu     sync.Mutex
	w      http.ResponseWriter
	rc     *http.ResponseController
	closed bool
	cancel func()
}

func newSSEEventWriter(ctx context.Context, w http.ResponseWriter, rc *http.ResponseController) *sseEventWriter {
	ew := &sseEventWriter{w: w, rc: rc}

	tickerCtx, cancel := context.WithCancel(ctx)
	ew.cancel = cancel
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-tickerCtx.Done():
				return
			case <-ticker.C:
				if !ew.ping() {
					return
				}
			}
		}
	}()

	return ew
}

// ping writes and flushes a comment. It reports false once the writer is
// closed or the write fails.
func (ew *sseEventWriter) ping() bool {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	if ew.closed {
		return false
	}
	if _, err := ew.w.Write([]byte(": ping\n\n")); err != nil {
		return false
	}
	ew.rc.Flush()
	return true
}

func (ew *sseEventWriter) WriteEvent(id string, event string, data any) error {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	if id != "" {
		_, err := ew.w.Write([]byte("id: " + id + "\n"))
		if err != nil {
			return err
		}
	}
	if event != "" {
		_, err := ew.w.Write([]byte("event: " + event + "\n"))
		if err != nil {
			return err
		}
	}
	dataBytes, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = ew.w.Write([]byte("data: " + string(dataBytes) + "\n\n"))
	return err
}

func (ew *sseEventWriter) WriteError(msg string) {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	_, _ = ew.w.Write([]byte("event: error\n"))
	dataBytes, _ := json.Marshal(map[string]string{
		"type":  "server_error",
		"error": msg,
	})
	_, _ = ew.w.Write([]byte("data: " + string(dataBytes) + "\n\n"))
}

func (ew *sseEventWriter) Flush() {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	ew.rc.Flush()
}

// Close stops the ping. A ping that is running finishes first, and no ping
// writes after Close returns.
func (ew *sseEventWriter) Close() {
	ew.mu.Lock()
	defer ew.mu.Unlock()
	ew.closed = true
	if ew.cancel != nil {
		ew.cancel()
		ew.cancel = nil
	}
}

type jsonlEventWriter struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func newJSONLEventWriter(w http.ResponseWriter, rc *http.ResponseController) *jsonlEventWriter {
	return &jsonlEventWriter{w: w, rc: rc}
}

func (ew *jsonlEventWriter) WriteEvent(id string, event string, data any) error {
	dataBytes, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = ew.w.Write(append(dataBytes, '\n'))
	return err
}

func (ew *jsonlEventWriter) WriteError(msg string) {
	dataBytes, _ := json.Marshal(map[string]string{
		"type":  "server_error",
		"error": msg,
	})
	_, _ = ew.w.Write(append(dataBytes, '\n'))
}

func (ew *jsonlEventWriter) Flush() {
	ew.rc.Flush()
}

func (ew *jsonlEventWriter) Close() {
	// no-op
}
