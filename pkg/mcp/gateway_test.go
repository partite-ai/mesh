package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/asset/memstore"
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
	link, ok := response.Output[1].(*resource.Link)
	if !ok {
		t.Fatalf("output 1 is %T, want a link", response.Output[1])
	}
	if request := link.ServerReadRequest(); request != (resource.ServerReadRequest{ConnectionID: "conn", URI: "file:///src/main.rs"}) {
		t.Errorf("read request = %+v", request)
	}
	if s := link.Summary(); s.Name != "main.rs" || s.Description != "entry point" || s.MediaType != "text/x-rust" {
		t.Errorf("summary = %+v", s)
	}
	meta, err := serializable.AppendRawJSON(nil, link.Meta())
	if err != nil {
		t.Fatal(err)
	}
	if string(meta) != `{"a":1,"b":2}` {
		t.Errorf("meta = %s, want its keys sorted", meta)
	}
}

// An embedded text resource keeps its text in an asset, and is named by the
// last segment of its URI. One for the user alone says so.
func TestEmbeddedTextResourceComesWithItsText(t *testing.T) {
	gateway := &Gateway{assetStore: memstore.New()}

	response, err := gateway.CreateToolCallResponse(context.Background(), "conn", toolResult(t, `{
		"content": [
			{"type": "resource", "resource": {"uri": "report://7/summary.json", "mimeType": "application/vnd.example.report+json", "text": "{\"total\":3}"}},
			{"type": "resource", "resource": {"uri": "report://7/chart.png", "mimeType": "image/png", "blob": "cG5n"}, "annotations": {"audience": ["user"]}}
		]
	}`))
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}
	embedded, ok := response.Output[0].(*resource.Embedded)
	if !ok {
		t.Fatalf("output 0 is %T, want an embedded resource", response.Output[0])
	}
	if s := embedded.Summary(); embedded.URI() != "report://7/summary.json" || s.Name != "summary.json" || s.MediaType != "application/vnd.example.report+json" || embedded.UserOnly() {
		t.Errorf("resource = %s %+v, user only %v", embedded.URI(), s, embedded.UserOnly())
	}
	if data, err := asset.ReadAll(context.Background(), embedded.Asset()); err != nil || string(data) != `{"total":3}` {
		t.Errorf("content = %q, %v, want the text", data, err)
	}
	chart, ok := response.Output[1].(*resource.Embedded)
	if !ok || !chart.UserOnly() {
		t.Fatalf("output 1 is %T, want an embedded resource only for the user", response.Output[1])
	}
	if data, err := asset.ReadAll(context.Background(), chart.Asset()); err != nil || string(data) != "png" {
		t.Errorf("chart content = %q, %v, want the bytes", data, err)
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
