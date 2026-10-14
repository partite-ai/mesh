package google

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/auth"
	"google.golang.org/genai"
)

type captureRoundTrip func(*http.Request) (*http.Response, error)

func (f captureRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type captureTokens struct{}

func (captureTokens) Token(context.Context) (*auth.Token, error) {
	return &auth.Token{Value: "test-token", Type: "Bearer", Expiry: time.Now().Add(time.Hour)}, nil
}

func TestUsageCaptureVertexAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("Vertex authentication lost")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":2}}`)
	}))
	defer srv.Close()
	client, err := genai.NewClient(t.Context(), &genai.ClientConfig{Backend: genai.BackendVertexAI, Project: "p", Location: "us-central1", Credentials: auth.NewCredentials(&auth.CredentialsOptions{TokenProvider: captureTokens{}}), HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	original := client.ClientConfig().HTTPClient
	wrapped, err := wrapUsageClient(t.Context(), client)
	if err != nil {
		t.Fatal(err)
	}
	if client.ClientConfig().HTTPClient != original {
		t.Fatal("original client mutated")
	}
	ctx, capture := withUsageCapture(t.Context())
	_, err = wrapped.Models.GenerateContent(ctx, "m", genai.Text("hi"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !capture.Complete || !strings.Contains(string(capture.RawUsage), "promptTokenCount") {
		t.Fatalf("authenticated response not captured: %#v", capture)
	}
}
func TestUsageCaptureConcurrent(t *testing.T) {
	transport := &usageCaptureTransport{next: captureRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"usageMetadata":{"promptTokenCount":` + r.URL.Query().Get("n") + `}}`))}, nil
	})}
	var wg sync.WaitGroup
	for i := 1; i <= 20; i++ {
		wg.Go(func() {
			ctx, capture := withUsageCapture(t.Context())
			req, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("http://test?n=%d", i), nil)
			resp, err := transport.RoundTrip(req)
			if err != nil {
				t.Error(err)
				return
			}
			_, err = io.ReadAll(resp.Body)
			if err != nil {
				t.Error(err)
			}
			resp.Body.Close()
			if string(capture.RawUsage) != fmt.Sprintf(`{"promptTokenCount":%d}`, i) || !capture.Complete {
				t.Errorf("request collector mixed: %#v", capture)
			}
		})
	}
	wg.Wait()
}

type captureErrorBody struct {
	closed bool
	sent   bool
	err    error
}

func (b *captureErrorBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		return copy(p, []byte(`{"usageMetadata":`)), b.err
	}
	return 0, io.EOF
}
func (b *captureErrorBody) Close() error { b.closed = true; return b.err }
func TestUsageCaptureBodyForwarding(t *testing.T) {
	failure := errors.New("read failure")
	inner := &captureErrorBody{err: failure}
	capture := &usageCapture{}
	body := &usageCaptureBody{inner: inner, capture: capture}
	p := make([]byte, 64)
	n, err := body.Read(p)
	if n != 17 || err != failure || string(p[:n]) != `{"usageMetadata":` {
		t.Fatalf("read changed: %q %v", p[:n], err)
	}
	if err := body.Close(); err != failure || !inner.closed {
		t.Fatal("Close not forwarded")
	}
	if capture.Complete {
		t.Fatal("broken body marked complete")
	}
	jar, _ := cookiejar.New(nil)
	redirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	httpClient := &http.Client{Timeout: 3 * time.Second, Jar: jar, CheckRedirect: redirect}
	client, err := genai.NewClient(t.Context(), &genai.ClientConfig{Backend: genai.BackendGeminiAPI, APIKey: "k", HTTPClient: httpClient})
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := wrapUsageClient(t.Context(), client)
	if err != nil {
		t.Fatal(err)
	}
	copied := wrapped.ClientConfig().HTTPClient
	if copied == httpClient || copied.Timeout != httpClient.Timeout || copied.Jar != jar || copied.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("HTTP client settings changed")
	}
	if copied.Transport.(*usageCaptureTransport).next != http.DefaultTransport || httpClient.Transport != nil {
		t.Fatal("default/original transport changed")
	}
}
func TestUsageCaptureLimit(t *testing.T) {
	for _, tc := range []struct{ name, raw, reason string }{
		{"overflow", `{"content":"` + strings.Repeat("x", 16*1024*1024) + `","usageMetadata":{"promptTokenCount":1}}`, "usage_capture_limit"},
		{"decode", `not-json`, "usage_capture_failed"},
		{"truncated", `{"usageMetadata":`, "usage_capture_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := &usageCapture{}
			body := &usageCaptureBody{inner: io.NopCloser(strings.NewReader(tc.raw)), capture: capture}
			got, err := io.ReadAll(body)
			if err != nil || string(got) != tc.raw {
				t.Fatal("capture changed response bytes")
			}
			body.Close()
			if capture.Complete || len(body.buffer) != 0 || !slices.Contains(capture.Diagnostics, tc.reason) {
				t.Fatalf("bad capture state: %#v", capture)
			}
		})
	}
	capture := &usageCapture{}
	raw := `{"usageMetadata":{"promptTokenCount":1,"extra":2},"promptFeedback":{"blockReason":"SAFETY","secret":"content"},"candidates":[{"content":"secret"}]}`
	body := &usageCaptureBody{inner: io.NopCloser(strings.NewReader(raw)), capture: capture}
	io.Copy(io.Discard, body)
	body.Close()
	var metadata map[string]any
	if err := json.Unmarshal(capture.ProviderMetadata, &metadata); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(capture.ProviderMetadata), "secret") || !capture.Complete || len(body.buffer) != 0 {
		t.Fatal("body content retained")
	}
}
