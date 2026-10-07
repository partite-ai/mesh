package rest

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// The check for an empty body peeks at it. A multipart body must still parse
// whole after that peek.
func TestParseConversationRequestReadsAMultipartBody(t *testing.T) {
	attachment := strings.Repeat("a", 10_000)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("input_message", `{"text":"hello"}`); err != nil {
		t.Fatalf("WriteField() = %v", err)
	}
	fw, err := mw.CreateFormFile("attachments", "notes.txt")
	if err != nil {
		t.Fatalf("CreateFormFile() = %v", err)
	}
	if _, err := io.WriteString(fw, attachment); err != nil {
		t.Fatalf("writing the attachment = %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	r := httptest.NewRequest("POST", "/conversations", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())

	got, _, resp := parseConversationRequest[newConversationWithInitialRequest](r, true)
	if resp != nil {
		t.Fatalf("parseConversationRequest() response = %#v, want nil", resp)
	}

	var message bytes.Buffer
	if err := serializable.WriteJSON(&message, got.Body); err != nil {
		t.Fatalf("WriteJSON() = %v", err)
	}
	if want := `{"text":"hello"}`; strings.TrimSpace(message.String()) != want {
		t.Errorf("input_message = %s, want %s", message.String(), want)
	}

	if len(got.Attachments) != 1 {
		t.Fatalf("got %d attachments, want 1", len(got.Attachments))
	}
	f, err := got.Attachments[0].Open()
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	defer f.Close()
	content, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("reading the attachment = %v", err)
	}
	if string(content) != attachment {
		t.Errorf("attachment has %d bytes, want %d", len(content), len(attachment))
	}
}

// An optional body that is empty leaves the options the headers set.
func TestParseConversationRequestAcceptsAnEmptyOptionalBody(t *testing.T) {
	r := httptest.NewRequest("POST", "/conversations", nil)
	r.Header.Set(headerConversationExternalID, "from-header")

	_, opts, resp := parseConversationRequest[newEmptyConversationRequest](r, false)
	if resp != nil {
		t.Fatalf("parseConversationRequest() response = %#v, want nil", resp)
	}
	if got := opts.ExternalID.Value(); got != "from-header" {
		t.Errorf("external ID = %q, want %q", got, "from-header")
	}
}

// An optional body is peeked at, and the JSON after the peek still decodes.
func TestParseConversationRequestReadsAnOptionalJSONBody(t *testing.T) {
	r := httptest.NewRequest("POST", "/conversations", strings.NewReader(`{"external_id":"from-body"}`))

	_, opts, resp := parseConversationRequest[newEmptyConversationRequest](r, false)
	if resp != nil {
		t.Fatalf("parseConversationRequest() response = %#v, want nil", resp)
	}
	if got := opts.ExternalID.Value(); got != "from-body" {
		t.Errorf("external ID = %q, want %q", got, "from-body")
	}
}

// A required body that is empty fails.
func TestParseConversationRequestRejectsAnEmptyRequiredBody(t *testing.T) {
	r := httptest.NewRequest("POST", "/conversations", nil)

	if _, _, resp := parseConversationRequest[newConversationWithInitialRequest](r, true); resp == nil {
		t.Error("parseConversationRequest() response = nil, want an error")
	}
}
