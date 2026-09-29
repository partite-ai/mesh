package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// toolResult decodes a tool result the way it arrives on the wire, so these
// tests cover both the SDK's content decoding and the gateway's handling of it.
func toolResult(t *testing.T, raw string) *sdk.CallToolResult {
	t.Helper()
	var result sdk.CallToolResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatalf("decode tool result: %v", err)
	}
	return &result
}

func textOutputs(t *testing.T, outputs []any) []string {
	t.Helper()
	got := make([]string, 0, len(outputs))
	for i, output := range outputs {
		if output == nil {
			t.Fatalf("output %d is nil", i)
		}
		text, ok := output.(serializable.VString)
		if !ok {
			t.Fatalf("output %d is %T, want a string", i, output)
		}
		got = append(got, string(text))
	}
	return got
}

// A server that needs sampling, elicitation or roots returns input_required.
// This client provides none of those, so the call has to fail loudly rather
// than look like an empty success.
func TestInputRequiredResultIsAnError(t *testing.T) {
	gateway := &Gateway{}

	_, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"resultType": "input_required",
		"inputRequests": {"login": {"method": "elicitation/create", "params": {}}},
		"requestState": "abc"
	}`))
	if err == nil {
		t.Fatal("expected an error for an input_required result")
	}
	withMessage, ok := errors.AsT[errors.ErrorWithMessage](err)
	if !ok {
		t.Fatalf("error carries no user-facing message: %v", err)
	}
	if !strings.Contains(withMessage.ErrorMessage(), "additional input") {
		t.Errorf("unexpected user message: %q", withMessage.ErrorMessage())
	}
}

// Results from servers on older revisions omit resultType, which means complete.
func TestAbsentResultTypeIsTreatedAsComplete(t *testing.T) {
	gateway := &Gateway{}

	response, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"content": [{"type": "text", "text": "hello"}]
	}`))
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}
	if got := textOutputs(t, response.Output); len(got) != 1 || got[0] != "hello" {
		t.Errorf("outputs = %q, want [hello]", got)
	}
}

func TestExplicitCompleteResultType(t *testing.T) {
	gateway := &Gateway{}

	response, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"resultType": "complete",
		"content": [{"type": "text", "text": "hello"}],
		"isError": true
	}`))
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}
	if !response.IsError {
		t.Error("isError was not carried through")
	}
	if got := textOutputs(t, response.Output); len(got) != 1 {
		t.Errorf("outputs = %q, want one entry", got)
	}
}

// resource_link arrived in 2025-06-18. It has no runtime equivalent here, so it
// is rendered as text rather than left as a hole in the output.
func TestResourceLinkIsRenderedAsText(t *testing.T) {
	gateway := &Gateway{}

	response, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"content": [
			{"type": "text", "text": "before"},
			{"type": "resource_link", "uri": "file:///src/main.rs", "name": "main.rs", "description": "entry point", "mimeType": "text/x-rust"},
			{"type": "text", "text": "after"}
		]
	}`))
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}

	got := textOutputs(t, response.Output)
	if len(got) != 3 {
		t.Fatalf("outputs = %q, want 3 entries", got)
	}
	if got[0] != "before" || got[2] != "after" {
		t.Errorf("surrounding text blocks lost: %q", got)
	}
	for _, want := range []string{"main.rs", "file:///src/main.rs", "text/x-rust", "entry point"} {
		if !strings.Contains(got[1], want) {
			t.Errorf("resource link description %q is missing %q", got[1], want)
		}
	}
}

// Servers SHOULD mirror structuredContent into a text block but not all do, so
// it must not be dropped when it is the only thing returned.
func TestStructuredContentOnlyResult(t *testing.T) {
	gateway := &Gateway{}

	response, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"content": [],
		"structuredContent": {"temperature": 22.5}
	}`))
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}
	got := textOutputs(t, response.Output)
	if len(got) != 1 || !strings.Contains(got[0], "22.5") {
		t.Errorf("outputs = %q, want the structured content rendered", got)
	}
}

// When a server returns both, the text blocks are authoritative and the
// structured copy is not duplicated into the output.
func TestStructuredContentNotDuplicatedAlongsideText(t *testing.T) {
	gateway := &Gateway{}

	response, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"content": [{"type": "text", "text": "{\"temperature\": 22.5}"}],
		"structuredContent": {"temperature": 22.5}
	}`))
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}
	if got := textOutputs(t, response.Output); len(got) != 1 {
		t.Errorf("outputs = %q, want only the text block", got)
	}
}

func TestInitializeRequestAdvertisesSingleLegacyVersion(t *testing.T) {
	encoded, err := encodeInitializeRequest("id-1")
	if err != nil {
		t.Fatalf("encodeInitializeRequest: %v", err)
	}

	var request struct {
		Method string `json:"method"`
		Params struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"params"`
	}
	if err := json.Unmarshal(encoded, &request); err != nil {
		t.Fatalf("decode initialize request: %v", err)
	}
	if request.Method != "initialize" {
		t.Errorf("method = %q", request.Method)
	}
	if request.Params.ProtocolVersion != legacyProtocolVersion {
		t.Errorf("protocolVersion = %q, want %q", request.Params.ProtocolVersion, legacyProtocolVersion)
	}
}
