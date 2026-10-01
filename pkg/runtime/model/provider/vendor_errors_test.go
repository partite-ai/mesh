package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go"
	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// The SDK error types format their message from the request and the
// response, so a test value carries both.
func openAIError(status int) error {
	return &openai.Error{
		StatusCode: status,
		Request:    httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil),
		Response:   &http.Response{StatusCode: status},
	}
}

func anthropicError(status int) error {
	return &anthropic.Error{
		StatusCode: status,
		Request:    httptest.NewRequest(http.MethodPost, "/v1/messages", nil),
		Response:   &http.Response{StatusCode: status},
	}
}

func googleError(status int) error {
	return genai.APIError{Code: status, Message: "answer"}
}

func TestAFourHundredOtherThanTimeoutAndRateLimitIsARejection(t *testing.T) {
	for _, build := range []func(int) error{openAIError, anthropicError, googleError} {
		for _, status := range []int{400, 401, 403, 404, 422} {
			if !isRejection(build(status)) {
				t.Errorf("%T %d: not a rejection", build(status), status)
			}
		}
		for _, status := range []int{408, 429, 500, 503, 529} {
			if isRejection(build(status)) {
				t.Errorf("%T %d: a rejection", build(status), status)
			}
		}
	}
}

func TestAVendorStatusErrorCarriesItsStatus(t *testing.T) {
	err := &VendorStatusError{StatusCode: 403, Message: "list Fireworks models for account acme: 403 Forbidden: no"}
	if codes := vendorStatuses(err); len(codes) != 1 || codes[0] != 403 {
		t.Fatalf("got %v", codes)
	}
	if !isRejection(err) {
		t.Fatal("a 403 is a rejection")
	}
	if err.Error() != err.Message {
		t.Fatalf("Error() = %q", err.Error())
	}
}

func TestAnErrorWithoutAStatusIsNotARejection(t *testing.T) {
	for _, err := range []error{
		&net.OpError{Op: "dial", Err: errors.New("connection refused")},
		context.DeadlineExceeded,
		errors.New("plain"),
	} {
		if codes := vendorStatuses(err); len(codes) != 0 {
			t.Errorf("%v: has a status: %v", err, codes)
		}
		if isRejection(err) {
			t.Errorf("%v: a rejection", err)
		}
	}
}

func TestTheStatusIsReadThroughWrapping(t *testing.T) {
	wrapped := fmt.Errorf("list models: %w", model.NewProviderError(openAIError(503)))
	if codes := vendorStatuses(wrapped); len(codes) != 1 || codes[0] != 503 {
		t.Fatalf("got %v", codes)
	}
	if !isRejection(fmt.Errorf("x: %w", anthropicError(404))) {
		t.Fatal("a wrapped 404 is a rejection")
	}
}

// Fireworks tries two listing routes. If both fail, it joins both errors
// with two %w. A refusal from one route counts whatever the other route
// said. An answer with no status, such as a missing listing or a network
// error, hides nothing beside it. The test builds the missing listing as
// plain text, because isRejection sees only its text.
func TestEachAnswerOfAJoinedErrorIsClassifiedOnItsOwn(t *testing.T) {
	missing := errors.New("the server serves no model listing: 404 Not Found")
	joined := func(documented, fallback error) error {
		return fmt.Errorf("documented route: %w; inference route: %w", documented, fallback)
	}
	refused := &VendorStatusError{StatusCode: 401, Message: "401 Unauthorized"}
	fault := &VendorStatusError{StatusCode: 500, Message: "500 Internal Server Error"}
	for _, err := range []error{
		joined(refused, missing),
		joined(refused, openAIError(500)),
		joined(fault, openAIError(401)),
	} {
		if !isRejection(err) {
			t.Errorf("%v: not a rejection", err)
		}
	}
	for _, err := range []error{
		joined(fault, missing),
		joined(&net.OpError{Op: "dial", Err: errors.New("connection refused")}, missing),
		joined(fault, openAIError(503)),
	} {
		if isRejection(err) {
			t.Errorf("%v: a rejection", err)
		}
	}
	if codes := vendorStatuses(joined(refused, openAIError(500))); len(codes) != 2 || codes[0] != 401 || codes[1] != 500 {
		t.Fatalf("got %v, want both answers in order", codes)
	}
}

// googleError builds its error by hand. This test gets the error from a real
// genai client, so it checks the shape that the SDK returns: a
// genai.APIError value, not a pointer.
func TestAGoogleAnswerIsReadFromTheRealClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"code":400,"message":"API key not valid","status":"INVALID_ARGUMENT"}}`))
	}))
	defer srv.Close()
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:      "k",
		Backend:     genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Models.GenerateContent(context.Background(), "gemini-test", genai.Text("hi"), nil)
	if codes := vendorStatuses(err); len(codes) != 1 || codes[0] != 400 {
		t.Fatalf("got %v", codes)
	}
	if !isRejection(err) {
		t.Fatal("a 400 is a rejection")
	}
}
