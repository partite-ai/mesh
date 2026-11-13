package webhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/handler"
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
)

// ComponentRequestHandler runs a javascript or wasm-component handler on
// the incoming request. The handler can change the body or reject the
// request. The body it leaves is parsed as JSON and sent to the mesh.
type ComponentRequestHandler struct {
	runtime *Runtime
	code    *HandlerCode
	limiter Limiter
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

	release, err := rh.limiter.Acquire(ctx, rh.runtime.instanceBytes(rh.code.Type))
	if err != nil {
		writeLimited(w, err)
		return
	}
	defer release()

	rejection, err := rh.run(ctx, req)
	if err != nil {
		log.Error(ctx, "webhook handler failed", "handlerType", rh.code.Type, "error", err)
		http.Error(w, "Error processing webhook", http.StatusInternalServerError)
		return
	}
	if rejection != nil {
		log.Info(ctx, "webhook handler rejected request", "status", rejection.Status, "message", rejection.Message)
		status := int(rejection.Status)
		if status < 400 || status > 599 {
			status = http.StatusBadRequest
		}
		http.Error(w, rejection.Message, status)
		return
	}

	input, err := serializable.ReadRawJSON(bytes.NewReader(req.body))
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "webhook handler left a body that is not JSON", slog.Any("error", err))
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	_, _, err = invokeWebhook(input)
	if err != nil {
		writeInvokeError(w, request, err)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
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
// the request, and an error when the handler failed.
func (rh *ComponentRequestHandler) run(ctx context.Context, req *requestResource) (*handler.Rejection, error) {
	ctx, cancel := rh.runtime.withCallTimeout(ctx)
	defer cancel()

	output := &limitedBuffer{limit: maxHandlerOutputBytes}
	defer func() {
		if output.Len() > 0 {
			log.Info(ctx, "webhook handler output", "output", output.String())
		}
	}()

	if sr := rh.runtime.scriptRuntime(rh.code.Type); sr != nil {
		script, err := rh.runtime.script(ctx, rh.code)
		if err != nil {
			return nil, err
		}
		inst, err := sr.acquire(ctx)
		if err != nil {
			return nil, err
		}
		inst.output.set(output)
		rejection, err := rh.runScript(ctx, inst, script, req)
		sr.release(ctx, inst, err == nil || errors.Is(err, errScriptRejected) || errors.Is(err, errHandlerFailed))
		return rejection, err
	}

	if rh.code.Type != configuration.WebhookHandlerTypeWasmComponent {
		return nil, fmt.Errorf("unsupported webhook handler type: %s", rh.code.Type)
	}
	hi, err := rh.runtime.newUploadedInstance(ctx, rh.code, output)
	if err != nil {
		return nil, err
	}
	defer hi.close(context.WithoutCancel(ctx))
	return rh.handle(ctx, hi, req)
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
		return nil, fmt.Errorf("%w: %s", errHandlerFailed, handleErr.Value)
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
