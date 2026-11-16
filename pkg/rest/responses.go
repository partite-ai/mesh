package rest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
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

// createdResponse answers that a resource was made at location.
type createdResponse struct {
	location string
	data     any
}

func (r createdResponse) CanCommit() bool {
	return true
}

func (r createdResponse) WriteResponse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", r.location)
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
	serializable.WriteRawJSON(w, r.data)
}

// contentResponse is the content of a resource, as it is stored. Its media
// type comes from whoever uploaded it or the server that returned it, so it is
// sent as a download that browsers neither sniff nor run: HTML or SVG content
// must never run script on the API's origin.
// contentResponse sends content as a download, copied from body as it is
// written, so the response holds no copy of its own. Writing it closes body.
type contentResponse struct {
	name      string
	mediaType string
	// size is the length of the content, when it is known.
	size optional.Optional[int64]
	body io.ReadCloser
}

func (r contentResponse) CanCommit() bool {
	return true
}

func (r contentResponse) Close() error {
	return r.body.Close()
}

func (r contentResponse) WriteResponse(w http.ResponseWriter) {
	defer r.body.Close()
	w.Header().Set("Content-Type", cmp.Or(r.mediaType, "application/octet-stream"))
	if r.size.HasValue() {
		w.Header().Set("Content-Length", strconv.FormatInt(r.size.Value(), 10))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": r.name})
	if disposition == "" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Disposition", disposition)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, r.body)
}

// conflictResponse refuses a request the target's state does not allow.
type conflictResponse struct {
	message string
}

func (r conflictResponse) CanCommit() bool {
	return false
}

func (r conflictResponse) WriteResponse(w http.ResponseWriter) {
	writeProblem(w, http.StatusConflict, r.message, "")
}

type notFoundResponse struct {
	message string
}

func (r notFoundResponse) CanCommit() bool {
	return false
}

func (r notFoundResponse) WriteResponse(w http.ResponseWriter) {
	writeProblem(w, http.StatusNotFound, r.message, "")
}

type parameterErrorResponse struct {
	parameter string
	message   string
}

func (r parameterErrorResponse) CanCommit() bool {
	return false
}

func (r parameterErrorResponse) WriteResponse(w http.ResponseWriter) {
	writeProblem(w, http.StatusBadRequest, r.message, r.parameter)
}

// tooLargeResponse refuses a request body over limit bytes.
type tooLargeResponse struct {
	limit int64
}

func (r tooLargeResponse) CanCommit() bool {
	return false
}

func (r tooLargeResponse) WriteResponse(w http.ResponseWriter) {
	writeProblem(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the body is larger than %d bytes", r.limit), "requestBody")
}

type unsupportedMediaTypeResponse struct{}

func (r unsupportedMediaTypeResponse) CanCommit() bool {
	return false
}

func (r unsupportedMediaTypeResponse) WriteResponse(w http.ResponseWriter) {
	writeProblem(w, http.StatusUnsupportedMediaType, "unsupported media type", "")
}

type notAcceptableResponse struct{}

func (r notAcceptableResponse) CanCommit() bool {
	return false
}

func (r notAcceptableResponse) WriteResponse(w http.ResponseWriter) {
	writeProblem(w, http.StatusNotAcceptable, "not acceptable", "")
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
	if retryLater, ok := errors.AsT[*errors.RetryLaterError](r.err); ok {
		w.Header().Set("Retry-After", retryLater.RetryAfter())
		problem := newProblem(http.StatusTooManyRequests, retryLater.Message)
		problem["code"] = retryLater.Code
		writeProblemDocument(w, http.StatusTooManyRequests, problem)
		return
	}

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

	writeProblem(w, status, message, "")
}

type funcResponse func(w http.ResponseWriter)

func (f funcResponse) CanCommit() bool {
	return false
}

func (f funcResponse) WriteResponse(w http.ResponseWriter) {
	f(w)
}

// writeProblem writes an RFC 9457 problem document. param names the input the
// problem is with, when it is one.
func writeProblem(w http.ResponseWriter, status int, detail, param string) {
	problem := newProblem(status, detail)
	if param != "" {
		problem["param"] = param
	}
	writeProblemDocument(w, status, problem)
}

func newProblem(status int, detail string) map[string]any {
	return map[string]any{
		"type":   "about:blank",
		"title":  http.StatusText(status),
		"status": status,
		"detail": detail,
	}
}

func writeProblemDocument(w http.ResponseWriter, status int, problem map[string]any) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem)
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
	_, _ = ew.w.Write([]byte("event: server_error\n"))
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
