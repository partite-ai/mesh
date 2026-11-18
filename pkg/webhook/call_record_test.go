package webhook

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// idOnlyConversation is a conversation that has only an ID.
type idOnlyConversation struct {
	conversation.Conversation
	id string
}

func (c idOnlyConversation) ID() string {
	return c.id
}

// recordedCall serves body to a handler running code, with invoke as the
// mesh, and returns the call it recorded.
func recordedCall(t *testing.T, rt *Runtime, code, body string, invoke func(serializable.Value) (conversation.Conversation, conversation.RequestID, error)) *configuration.WebhookHandlerCallCreateParams {
	t.Helper()
	var recorded []*configuration.WebhookHandlerCallCreateParams
	rh := rt.NewRequestHandler(&HandlerCode{Type: configuration.WebhookHandlerTypeJavaScript, OpenCode: codeOpener([]byte(code)), CodeSHA256: codeSHA256([]byte(code))}, NewMemoryBudget(1024),
		func(_ context.Context, call *configuration.WebhookHandlerCallCreateParams) {
			recorded = append(recorded, call)
		})
	req := httptest.NewRequest(http.MethodPost, "https://hooks.example.com/webhooks/abc", strings.NewReader(body))
	baseurl.BaseURLMiddleware(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rh.HandleRequest(w, r, invoke)
	})).ServeHTTP(httptest.NewRecorder(), req)
	if len(recorded) != 1 {
		t.Fatalf("%d calls recorded, want 1", len(recorded))
	}
	return recorded[0]
}

func startsConversation(id string) func(serializable.Value) (conversation.Conversation, conversation.RequestID, error) {
	return func(serializable.Value) (conversation.Conversation, conversation.RequestID, error) {
		return idOnlyConversation{id: id}, "req-1", nil
	}
}

// TestACallIsRecordedWithItsOutcome checks what is recorded for each way a
// call can end: the outcome, what the sender was answered, and the detail the
// sender wasn't given.
func TestACallIsRecordedWithItsOutcome(t *testing.T) {
	rt := newTestRuntime(t)
	refusedByMesh := func(serializable.Value) (conversation.Conversation, conversation.RequestID, error) {
		return nil, "", errors.Enhanced(errors.New("input does not match")).
			WithCategory(errors.ErrorCategoryValidation).
			WithUserMessage("the body does not fit the input")
	}
	cases := []struct {
		name      string
		code      string
		invoke    func(serializable.Value) (conversation.Conversation, conversation.RequestID, error)
		outcome   configuration.WebhookHandlerCallOutcome
		status    int
		message   string
		errorPart string
		output    string
		convoID   string
	}{
		{"accepted", `export function handle() { console.log("seen"); }`, startsConversation("conv-1"),
			configuration.WebhookHandlerCallAccepted, http.StatusOK, "", "", "seen", "conv-1"},
		{"rejected", `export function handle() { return { status: 401, message: "bad signature" }; }`, startsConversation("unused"),
			configuration.WebhookHandlerCallRejected, http.StatusUnauthorized, "bad signature", "", "", ""},
		{"failed", `export function handle() { console.error("about to"); throw new Error("boom"); }`, startsConversation("unused"),
			configuration.WebhookHandlerCallFailed, http.StatusInternalServerError, "Error processing webhook", "boom", "about to", ""},
		{"body not JSON", `export function handle(request) { request.setBody("not json"); }`, startsConversation("unused"),
			configuration.WebhookHandlerCallUndelivered, http.StatusBadRequest, "Invalid request body", "not JSON", "", ""},
		{"refused by the mesh", `export function handle() {}`, refusedByMesh,
			configuration.WebhookHandlerCallUndelivered, http.StatusBadRequest, "the body does not fit the input", "input does not match", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			call := recordedCall(t, rt, tc.code, `{"a":1}`, tc.invoke)
			if call.Outcome != tc.outcome || call.Status != tc.status || call.Message != tc.message {
				t.Errorf("outcome, status, message = %s, %d, %q; want %s, %d, %q", call.Outcome, call.Status, call.Message, tc.outcome, tc.status, tc.message)
			}
			if (tc.errorPart == "") != (call.Error == "") || !strings.Contains(call.Error, tc.errorPart) {
				t.Errorf("error = %q, want one containing %q", call.Error, tc.errorPart)
			}
			if !strings.Contains(call.Output, tc.output) || (tc.output == "") != (call.Output == "") {
				t.Errorf("output = %q, want one containing %q", call.Output, tc.output)
			}
			if got := call.ConversationID.Value(); got != tc.convoID {
				t.Errorf("conversation = %q, want %q", got, tc.convoID)
			}
			if call.RequestMethod != http.MethodPost || string(call.RequestBody) != `{"a":1}` || call.RequestBodySize != 7 {
				t.Errorf("request = %s %q of %d bytes", call.RequestMethod, call.RequestBody, call.RequestBodySize)
			}
		})
	}
}

// TestACallThatRunsOutOfTimeSaysSo checks that a handler stopped at its time
// limit is recorded as having run past it.
func TestACallThatRunsOutOfTimeSaysSo(t *testing.T) {
	ctx := context.Background()
	rt, err := NewRuntime(ctx, RuntimeOptions{CallTimeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(ctx) })
	call := recordedCall(t, rt, `export function handle() { for (;;) {} }`, `{}`, startsConversation("unused"))
	if call.Outcome != configuration.WebhookHandlerCallFailed || !strings.Contains(call.Error, "time limit of 100ms") {
		t.Errorf("outcome %s, error %q; want failed past the time limit", call.Outcome, call.Error)
	}
}

// TestRecordedRequestFitsTheBudget checks that a recorded request keeps its
// headers first, with credentials redacted, then as much body as fits.
func TestRecordedRequestFitsTheBudget(t *testing.T) {
	header := http.Header{
		"Authorization":       {"Bearer s3cret"},
		"Cookie":              {"session=s3cret"},
		"Proxy-Authorization": {"Basic s3cret"},
		"X-Hub-Signature-256": {"sha256=abc"},
	}
	wantHeaders := "Authorization: [redacted]\nCookie: [redacted]\nProxy-Authorization: [redacted]\nX-Hub-Signature-256: sha256=abc\n"

	headers, body := recordedRequest(header, []byte("small"))
	if headers != wantHeaders || string(body) != "small" {
		t.Errorf("small request = %q, %q", headers, body)
	}

	big := []byte(strings.Repeat("b", maxRecordedRequestBytes))
	headers, body = recordedRequest(header, big)
	if len(headers)+len(body) != maxRecordedRequestBytes || headers != wantHeaders {
		t.Errorf("large body: %d header and %d body bytes, want %d in all with every header", len(headers), len(body), maxRecordedRequestBytes)
	}

	many := http.Header{}
	for i := range 2000 {
		many.Set(fmt.Sprintf("X-Header-%04d", i), strings.Repeat("v", 30))
	}
	headers, body = recordedRequest(many, big)
	if len(headers) > maxRecordedRequestBytes || len(headers) < maxRecordedRequestBytes-100 || !strings.HasSuffix(headers, "\n") {
		t.Errorf("many headers: %d bytes kept, want whole lines up to %d", len(headers), maxRecordedRequestBytes)
	}
	if len(body) != maxRecordedRequestBytes-len(headers) {
		t.Errorf("many headers: %d body bytes kept, want what is left", len(body))
	}
}

// TestARejectionMessageIsCut checks that a long rejection message reaches the
// sender, the log and the record cut to its limit, without a split character.
func TestARejectionMessageIsCut(t *testing.T) {
	rt := newTestRuntime(t)
	call := recordedCall(t, rt, `export function handle() { return { status: 400, message: "a" + "é".repeat(100000) }; }`, `{}`, startsConversation("unused"))
	if call.Outcome != configuration.WebhookHandlerCallRejected || call.Status != http.StatusBadRequest {
		t.Fatalf("outcome %s, status %d; want rejected, 400", call.Outcome, call.Status)
	}
	if len(call.Message) > maxRejectionMessageBytes || len(call.Message) < maxRejectionMessageBytes-1 || !utf8.ValidString(call.Message) {
		t.Errorf("message of %d bytes, valid UTF-8 %v; want it cut to %d bytes on a character", len(call.Message), utf8.ValidString(call.Message), maxRejectionMessageBytes)
	}
}

// TestAHandlerErrorIsCut checks that a long error a handler throws is kept
// only to the output limit.
func TestAHandlerErrorIsCut(t *testing.T) {
	rt := newTestRuntime(t)
	call := recordedCall(t, rt, `export function handle() { throw new Error("x".repeat(100000)); }`, `{}`, startsConversation("unused"))
	if call.Outcome != configuration.WebhookHandlerCallFailed || len(call.Error) > maxHandlerOutputBytes+100 {
		t.Errorf("outcome %s with an error of %d bytes; want failed, cut to about %d", call.Outcome, len(call.Error), maxHandlerOutputBytes)
	}
}

// TestAValueOverTheLiftLimitFailsTheCall checks that a handler can't make the
// host take a value larger than the lift limit: the call fails, and its
// instance is closed.
func TestAValueOverTheLiftLimitFailsTheCall(t *testing.T) {
	rt := newTestRuntime(t)
	call := recordedCall(t, rt, `export function handle() { return { status: 400, message: "a".repeat(3 * 1024 * 1024) }; }`, `{}`, startsConversation("unused"))
	if call.Outcome != configuration.WebhookHandlerCallFailed || call.Status != http.StatusInternalServerError {
		t.Errorf("outcome %s, status %d; want failed, 500", call.Outcome, call.Status)
	}
	rt.js.mu.Lock()
	idle := len(rt.js.idle)
	rt.js.mu.Unlock()
	if idle != 0 {
		t.Errorf("%d instances kept after the call failed, want the instance closed", idle)
	}
	// The next call gets a working instance.
	if call := recordedCall(t, rt, `export function handle() {}`, `{}`, startsConversation("conv-1")); call.Outcome != configuration.WebhookHandlerCallAccepted {
		t.Errorf("next call: outcome %s, error %q; want accepted", call.Outcome, call.Error)
	}
}
