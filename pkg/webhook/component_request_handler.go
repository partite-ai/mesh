package webhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/handler"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
	"github.com/partite-ai/optional"
)

// ComponentRequestHandler runs a javascript handler on the incoming
// request. The handler can change the body or reject the
// request. The body it leaves is parsed as JSON and sent to the mesh.
type ComponentRequestHandler struct {
	runtime    *Runtime
	code       *HandlerCode
	limiter    Limiter
	recordCall func(context.Context, *configuration.WebhookHandlerCallCreateParams)
}

func (rh *ComponentRequestHandler) HandleRequest(w http.ResponseWriter, request *http.Request, invokeWebhook func(serializable.Value) (conversation.Conversation, conversation.RequestID, error)) {
	ctx := request.Context()

	bodyReader := http.MaxBytesReader(w, request.Body, WebhookHandlerMaxBodySizeBytes)
	defer bodyReader.Close()
	body, err := io.ReadAll(bodyReader)
	if err != nil {
		log.Error(ctx, "error reading webhook request body", "error", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	req := &requestResource{
		method: request.Method,
		url:    requestURL(ctx, request),
		header: request.Header.Clone(),
		body:   body,
	}

	release, err := rh.limiter.Acquire(ctx, rh.runtime.js.instanceBytes())
	if err != nil {
		writeLimited(w, err)
		return
	}
	defer release()

	// A call that ran is recorded for the destination's owner, with what the
	// sender was answered.
	call := &configuration.WebhookHandlerCallCreateParams{RequestMethod: request.Method, RequestBodySize: int64(len(body))}
	call.RequestHeaders, call.RequestBody = recordedRequest(request.Header, body)
	answer := &recordedAnswer{ResponseWriter: w, message: limitedBuffer{limit: maxHandlerOutputBytes}}
	w = answer
	if rh.recordCall != nil {
		started := time.Now()
		defer func() {
			call.DurationMs = time.Since(started).Milliseconds()
			call.Status = answer.status
			call.Message = strings.TrimSuffix(answer.message.String(), "\n")
			rh.recordCall(context.WithoutCancel(ctx), call)
		}()
	}

	rejection, output, err := rh.run(ctx, req)
	call.Output = output
	if err != nil {
		log.Error(ctx, "webhook handler failed", "handlerType", rh.code.Type, "error", err)
		call.Outcome = configuration.WebhookHandlerCallFailed
		call.Error = err.Error()
		http.Error(w, "Error processing webhook", http.StatusInternalServerError)
		return
	}
	if rejection != nil {
		message := truncateText(rejection.Message, maxRejectionMessageBytes)
		log.Info(ctx, "webhook handler rejected request", "status", rejection.Status, "message", message)
		call.Outcome = configuration.WebhookHandlerCallRejected
		status := int(rejection.Status)
		if status < 400 || status > 599 {
			status = http.StatusBadRequest
		}
		http.Error(w, message, status)
		return
	}

	input, err := serializable.ReadRawJSON(bytes.NewReader(req.body))
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "webhook handler left a body that is not JSON", slog.Any("error", err))
		call.Outcome = configuration.WebhookHandlerCallUndelivered
		call.Error = fmt.Sprintf("the handler left a body that is not JSON: %v", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	convo, _, err := invokeWebhook(input)
	if err != nil {
		call.Outcome = configuration.WebhookHandlerCallUndelivered
		call.Error = err.Error()
		writeInvokeError(w, request, err)
		return
	}
	call.Outcome = configuration.WebhookHandlerCallAccepted
	if convo != nil {
		call.ConversationID = optional.Of(string(convo.ID()))
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
}

// maxRejectionMessageBytes is the most of a handler's rejection message that
// is sent to the sender, logged or recorded.
const maxRejectionMessageBytes = 1024

// truncateText cuts s to at most limit bytes, without splitting a character.
func truncateText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit], "")
}

// maxRecordedRequestBytes is how much of a request a call record keeps: its
// headers first, then as much of the body as fits.
const maxRecordedRequestBytes = 64 * 1024

// redactedHeaders may carry a credential, so a call record keeps them without
// their values.
var redactedHeaders = []string{"Authorization", "Proxy-Authorization", "Cookie"}

// recordedRequest is the part of a request a call record keeps: its headers as
// "Name: value" lines, then the start of its body.
func recordedRequest(header http.Header, body []byte) (string, []byte) {
	var lines strings.Builder
headers:
	for _, name := range slices.Sorted(maps.Keys(header)) {
		for _, value := range header[name] {
			if slices.Contains(redactedHeaders, http.CanonicalHeaderKey(name)) {
				value = "[redacted]"
			}
			line := name + ": " + value + "\n"
			if lines.Len()+len(line) > maxRecordedRequestBytes {
				break headers
			}
			lines.WriteString(line)
		}
	}
	recordedBody := make([]byte, min(len(body), maxRecordedRequestBytes-lines.Len()))
	copy(recordedBody, body)
	return lines.String(), recordedBody
}

// recordedAnswer passes the answer to a request through, and keeps its status
// and the start of its body: the message a refused sender is given.
type recordedAnswer struct {
	http.ResponseWriter
	status  int
	message limitedBuffer
}

func (a *recordedAnswer) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
	a.ResponseWriter.WriteHeader(status)
}

func (a *recordedAnswer) Write(p []byte) (int, error) {
	if a.status == 0 {
		a.status = http.StatusOK
	}
	a.message.Write(p)
	return a.ResponseWriter.Write(p)
}

// writeLimited answers a request whose call the limiter refused. Both answers
// ask the sender to try again shortly.
func writeLimited(w http.ResponseWriter, err error) {
	w.Header().Set("Retry-After", "1")
	if errors.Is(err, ErrTooManyRequests) {
		http.Error(w, "Too many webhook requests", http.StatusTooManyRequests)
		return
	}
	http.Error(w, "The webhook cannot be processed right now", http.StatusServiceUnavailable)
}

// run calls the handler. It returns a rejection when the handler rejected
// the request, and an error when the handler failed, with the handler's
// output either way.
func (rh *ComponentRequestHandler) run(ctx context.Context, req *requestResource) (*handler.Rejection, string, error) {
	if rh.code.Type != configuration.WebhookHandlerTypeJavaScript {
		return nil, "", fmt.Errorf("unsupported webhook handler type: %s", rh.code.Type)
	}
	// The time limit starts once there is an instance, so the first call
	// does not pay for compiling the runtime.
	sr := rh.runtime.js
	inst, err := sr.acquire(ctx)
	if err != nil {
		return nil, "", err
	}
	ctx, cancel := rh.runtime.withCallTimeout(ctx)
	defer cancel()

	output := &limitedBuffer{limit: maxHandlerOutputBytes}
	defer func() {
		if output.Len() > 0 {
			log.Info(ctx, "webhook handler output", "output", output.String())
		}
	}()
	inst.output.set(output)

	script, err := rh.runtime.script(ctx, rh.code)
	if err != nil {
		sr.release(ctx, inst, true)
		return nil, "", err
	}
	rejection, err := rh.runScript(ctx, inst, script, req)
	sr.release(ctx, inst, err == nil || errors.Is(err, errScriptRejected) || errors.Is(err, errHandlerFailed))
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("the handler ran past its time limit of %s: %w", rh.runtime.callTimeout, err)
	}
	return rejection, output.String(), err
}

func (rh *ComponentRequestHandler) runScript(ctx context.Context, inst *scriptInstance, script []byte, req *requestResource) (*handler.Rejection, error) {
	if err := inst.loadScript(ctx, script); err != nil {
		return nil, err
	}
	return rh.handle(ctx, inst.handlerInstance, req)
}

// errHandlerFailed is returned when a handler reported that it failed, as
// opposed to trapping. The instance is still usable.
var errHandlerFailed = errors.New("webhook handler failed")

func (rh *ComponentRequestHandler) handle(ctx context.Context, hi *handlerInstance, req *requestResource) (*handler.Rejection, error) {
	result, err := hi.handler.Handle(ctx,
		types.NewRequestHandleIn(hi.typesInst, req),
		types.NewConfigHandleIn(hi.typesInst, &configResource{values: rh.code.Config, secrets: rh.code.Secrets}),
	)
	if err != nil {
		return nil, err
	}
	failure, ok := result.(handler.Result_HandleErrorErr)
	if !ok {
		return nil, nil
	}
	switch handleErr := failure.Value.(type) {
	case handler.HandleErrorRejected:
		return &handleErr.Value, nil
	case handler.HandleErrorFailed:
		return nil, fmt.Errorf("%w: %s", errHandlerFailed, truncateText(handleErr.Value, maxHandlerOutputBytes))
	default:
		return nil, fmt.Errorf("unknown webhook handler error %T", handleErr)
	}
}

// requestURL rebuilds the URL the sender used: the base URL the API is
// reached at, with the request's path after the base's own, so a prefix a
// proxy in front of mesh takes off is put back. The path and query keep their
// escaping, so a handler that checks a signature over the URL sees what was
// signed.
func requestURL(ctx context.Context, request *http.Request) string {
	base := baseurl.BaseURL(ctx)
	sent := *base
	sent.Path = strings.TrimSuffix(base.Path, "/") + request.URL.Path
	sent.RawPath = ""
	if request.URL.RawPath != "" {
		sent.RawPath = strings.TrimSuffix(base.EscapedPath(), "/") + request.URL.RawPath
	}
	sent.RawQuery = request.URL.RawQuery
	return sent.String()
}

// limitedBuffer keeps the first limit bytes written to it and drops the
// rest.
type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); room > 0 {
		if len(p) > room {
			b.Buffer.Write(p[:room])
		} else {
			b.Buffer.Write(p)
		}
	}
	return len(p), nil
}
