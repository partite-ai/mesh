package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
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

// A resource_link becomes a resource returned by the connection, in its place
// among the text blocks. Nothing is read from the server.
func TestResourceLinkIsReturnedAsAResource(t *testing.T) {
	gateway := &Gateway{}

	response, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"content": [
			{"type": "text", "text": "before"},
			{"type": "resource_link", "uri": "file:///src/main.rs", "name": "main.rs", "description": "entry point", "mimeType": "text/x-rust", "_meta": {"b": 2, "a": 1}},
			{"type": "text", "text": "after"}
		]
	}`))
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}
	if len(response.Output) != 3 {
		t.Fatalf("outputs = %v, want 3 entries", response.Output)
	}
	if response.Output[0] != serializable.VString("before") || response.Output[2] != serializable.VString("after") {
		t.Errorf("surrounding text blocks lost: %v", response.Output)
	}
	returned, ok := response.Output[1].(*resource.Returned)
	if !ok {
		t.Fatalf("output 1 is %T, want a returned resource", response.Output[1])
	}
	want := resource.Descriptor{
		Source:      "mcp://conn",
		URI:         "file:///src/main.rs",
		Name:        "main.rs",
		Description: "entry point",
		MimeType:    "text/x-rust",
	}
	got := returned.Resource
	got.Meta = nil
	if got != want {
		t.Errorf("resource = %+v, want %+v", got, want)
	}
	meta, err := serializable.AppendJSON(nil, returned.Resource.Meta)
	if err != nil {
		t.Fatal(err)
	}
	if string(meta) != `{"a":1,"b":2}` {
		t.Errorf("meta = %s, want its keys sorted", meta)
	}
	if returned.Content != nil {
		t.Errorf("a link came with content %v", returned.Content)
	}
}

// An embedded text resource comes with its text.
func TestEmbeddedTextResourceComesWithItsText(t *testing.T) {
	gateway := &Gateway{}

	response, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"content": [
			{"type": "resource", "resource": {"uri": "report://7", "mimeType": "application/vnd.example.report+json", "text": "{\"total\":3}"}}
		]
	}`))
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}
	returned, ok := response.Output[0].(*resource.Returned)
	if !ok {
		t.Fatalf("output 0 is %T, want a returned resource", response.Output[0])
	}
	if returned.Resource.URI != "report://7" || returned.Resource.MimeType != "application/vnd.example.report+json" {
		t.Errorf("resource = %+v", returned.Resource)
	}
	if returned.Content != serializable.VString(`{"total":3}`) {
		t.Errorf("content = %v, want the text", returned.Content)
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
