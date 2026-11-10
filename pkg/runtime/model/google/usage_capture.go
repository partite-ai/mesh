package google

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/partite-ai/mesh/pkg/httptransport"
	"github.com/partite-ai/mesh/pkg/runtime/model/internal/usagejson"
	"google.golang.org/genai"
)

const usageCaptureLimit = 16 * 1024 * 1024

type usageCapture struct {
	RawUsage         json.RawMessage
	ProviderMetadata json.RawMessage
	Complete         bool
	Diagnostics      []string
}
type usageCaptureKey struct{}
type usageCaptureTransport struct{ next http.RoundTripper }

func (t *usageCaptureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = httptransport.Shared
	}
	resp, err := next.RoundTrip(req)
	if err != nil || resp == nil {
		return resp, err
	}
	capture, _ := req.Context().Value(usageCaptureKey{}).(*usageCapture)
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if capture != nil && resp.Body != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 && (contentType == "application/json" || strings.HasSuffix(contentType, "+json")) {
		// Retries keep the request context, but only this final successful body
		// supplies evidence. Do not keep a shared last-response collector.
		capture.RawUsage = nil
		capture.ProviderMetadata = nil
		capture.Complete = false
		resp.Body = &usageCaptureBody{inner: resp.Body, capture: capture}
	}
	return resp, err
}

type usageCaptureBody struct {
	inner    io.ReadCloser
	capture  *usageCapture
	buffer   []byte
	overflow bool
	done     bool
}

func (b *usageCaptureBody) Read(p []byte) (int, error) {
	n, err := b.inner.Read(p)
	if !b.done && !b.overflow {
		if n > usageCaptureLimit-len(b.buffer) {
			b.overflow = true
			b.buffer = nil
			usagejson.Diagnostic(&b.capture.Diagnostics, "usage_capture_limit")
		} else if n > 0 {
			needed := len(b.buffer) + n
			if needed > cap(b.buffer) {
				capacity := min(usageCaptureLimit, max(needed, max(4096, 2*cap(b.buffer))))
				grown := make([]byte, len(b.buffer), capacity)
				copy(grown, b.buffer)
				b.buffer = grown
			}
			b.buffer = append(b.buffer, p[:n]...)
		}
	}
	if err != nil && !b.done {
		b.done = true
		if err == io.EOF && !b.overflow {
			b.extract()
		} else if !b.overflow {
			usagejson.Diagnostic(&b.capture.Diagnostics, "usage_capture_failed")
		}
		b.buffer = nil
	}
	return n, err
}

func (b *usageCaptureBody) extract() {
	envelope := usagejson.Decode(b.buffer, &b.capture.Diagnostics)
	if envelope == nil {
		return
	}
	raw := envelope["usageMetadata"]
	if usagejson.Decode(raw, &b.capture.Diagnostics) == nil {
		return
	}
	b.capture.RawUsage = append(json.RawMessage(nil), raw...)
	b.capture.Complete = true
	feedback := usagejson.Decode(envelope["promptFeedback"], &b.capture.Diagnostics)
	if reason := feedback.String("blockReason"); reason != "" {
		b.capture.ProviderMetadata, _ = json.Marshal(map[string]any{"prompt_feedback": map[string]string{"block_reason": reason}})
	}
}

func (b *usageCaptureBody) Close() error {
	if !b.done && !b.overflow {
		usagejson.Diagnostic(&b.capture.Diagnostics, "usage_capture_failed")
	}
	b.done = true
	b.buffer = nil
	return b.inner.Close()
}

func withUsageCapture(ctx context.Context) (context.Context, *usageCapture) {
	capture := &usageCapture{}
	return context.WithValue(ctx, usageCaptureKey{}, capture), capture
}

func wrapUsageClient(ctx context.Context, client *genai.Client) (*genai.Client, error) {
	config := client.ClientConfig()
	original := config.HTTPClient
	copied := http.Client{}
	if original != nil {
		copied = *original
	}
	next := copied.Transport
	if next == nil {
		next = httptransport.Shared
	}
	copied.Transport = &usageCaptureTransport{next: next}
	config.HTTPClient = &copied
	return genai.NewClient(ctx, &config)
}
