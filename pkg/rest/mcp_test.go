package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func answerType(property string) *serializable.TMap {
	return &serializable.TMap{Properties: serializable.TProperties{
		{Name: property, Type: &serializable.TString{}, Required: true},
	}}
}

func TestMCPIntentTool(t *testing.T) {
	intent := chatIntent("chat")
	intent.Responses = []*mesh.ResponseDescription{{Name: "respond", MessageType: answerType("answer")}}
	tool, err := mcpIntentTool(intent)
	if err != nil {
		t.Fatal(err)
	}
	if tool.Name != "chat" {
		t.Errorf("name = %q", tool.Name)
	}
	if got := tool.InputSchema.(map[string]any)["type"]; got != "object" {
		t.Errorf("input schema type = %v", got)
	}
	if output := tool.OutputSchema.(map[string]any); output["anyOf"] != nil || output["properties"] == nil {
		t.Errorf("one response: output schema = %v, want the response's schema", output)
	}

	intent.Responses = append(intent.Responses, &mesh.ResponseDescription{Name: "refuse", MessageType: answerType("reason")})
	tool, err = mcpIntentTool(intent)
	if err != nil {
		t.Fatal(err)
	}
	output := tool.OutputSchema.(map[string]any)
	anyOf, _ := output["anyOf"].([]any)
	if output["type"] != "object" || len(anyOf) != 2 {
		t.Errorf("two responses: output schema = %v, want an object of anyOf two", output)
	}

	tool, err = mcpIntentTool(&mesh.IntentDescription{Name: "bare"})
	if err != nil {
		t.Fatal(err)
	}
	if tool.InputSchema.(map[string]any)["type"] != "object" || tool.OutputSchema != nil {
		t.Errorf("no types: input %v, output %v", tool.InputSchema, tool.OutputSchema)
	}
}

func TestMCPElicitationForm(t *testing.T) {
	var schema map[string]any
	err := json.Unmarshal([]byte(`{"type":"object","required":["name","tags"],"properties":{
		"name":{"type":"string"},
		"color":{"type":"array","items":{"type":"string","enum":["red","blue"]}},
		"tags":{"type":"array","items":{"type":"string"},"description":"The tags."},
		"address":{"type":"object","properties":{"city":{"type":"string"}}}
	}}`), &schema)
	if err != nil {
		t.Fatal(err)
	}
	form, jsonProperties, ok := mcpElicitationForm(schema)
	if !ok {
		t.Fatal("an object schema is a form")
	}
	if !jsonProperties["tags"] || !jsonProperties["address"] || len(jsonProperties) != 2 {
		t.Errorf("JSON properties = %v, want tags and address", jsonProperties)
	}
	properties := form["properties"].(map[string]any)
	tags := properties["tags"].(map[string]any)
	if tags["type"] != "string" || !strings.HasPrefix(tags["description"].(string), "The tags. A JSON value") {
		t.Errorf("tags = %v, want a string that holds JSON", tags)
	}
	if properties["color"].(map[string]any)["type"] != "array" || properties["name"].(map[string]any)["type"] != "string" {
		t.Errorf("simple properties changed: %v", properties)
	}
	if jsonOf(form["required"]) != `["name","tags"]` {
		t.Errorf("required = %v", form["required"])
	}

	if _, _, ok := mcpElicitationForm(map[string]any{"type": "string"}); ok {
		t.Error("a string schema is not a form")
	}
}

func TestMCPDecodeJSONProperties(t *testing.T) {
	got, err := mcpDecodeJSONProperties(
		map[string]any{"name": "[not json]", "tags": `["a","b"]`, "address": map[string]any{"city": "Oslo"}},
		map[string]bool{"tags": true, "address": true})
	if err != nil {
		t.Fatal(err)
	}
	if jsonOf(got) != `{"address":{"city":"Oslo"},"name":"[not json]","tags":["a","b"]}` {
		t.Errorf("decoded = %s", jsonOf(got))
	}

	if _, err := mcpDecodeJSONProperties(map[string]any{"tags": "a, b"}, map[string]bool{"tags": true}); err == nil {
		t.Error("a JSON property that holds no JSON is an error")
	}
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestReadMCPRequestProgress(t *testing.T) {
	first := conversation.RequestOutput{ID: 1, OutputType: conversation.RequestOutputTypeTask}
	answer := conversation.RequestOutput{ID: 2, OutputType: conversation.RequestOutputTypeTaskResponse, InReplyTo: optional.Of[conversation.RequestOutputID](1)}
	message := conversation.RequestOutput{ID: 3, OutputType: conversation.RequestOutputTypeMessage, Data: serializable.VString("on it")}
	second := conversation.RequestOutput{ID: 4, OutputType: conversation.RequestOutputTypeTask}

	progress := readMCPRequestProgress([]conversation.RequestOutput{first, answer, message, second})
	if !progress.openMeshTask.HasValue() || progress.openMeshTask.Value().ID != 4 {
		t.Errorf("open mesh task = %v, want the unanswered one", progress.openMeshTask)
	}
	if progress.final.HasValue() || progress.lastMessage != "on it" {
		t.Errorf("progress = %+v", progress)
	}

	response := conversation.RequestOutput{ID: 5, OutputType: conversation.RequestOutputTypeResponse}
	progress = readMCPRequestProgress([]conversation.RequestOutput{message, response})
	if !progress.final.HasValue() || progress.final.Value().ID != 5 {
		t.Errorf("final = %v, want the response", progress.final)
	}
}

// A tool call that sends nothing for longer than a load balancer allows gets a
// keep-alive comment on its response stream, and its result after that.
func TestASilentMCPToolCallIsKeptAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		server := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1"}, nil)
		server.AddTool(&sdk.Tool{Name: "slow", InputSchema: map[string]any{"type": "object"}},
			func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				<-release
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "done"}}}, nil
			})
		opts := mcpHandlerOptions
		handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &opts)

		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"slow","arguments":{}}}`
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Mcp-Protocol-Version", "2025-06-18")
		w := &streamResponse{t: t, header: http.Header{}}
		served := make(chan struct{})
		go func() {
			handler.ServeHTTP(w, r)
			close(served)
		}()

		time.Sleep(15 * time.Second)
		synctest.Wait()
		if got := w.body.String(); got != ":\n\n" {
			t.Errorf("after 15 silent seconds the stream holds %q, want one keep-alive comment", got)
		}

		close(release)
		<-served
		w.done = true
		if got := w.body.String(); !strings.Contains(got, `"text":"done"`) {
			t.Errorf("the stream holds %q, want the tool's result after the keep-alive", got)
		}

		// Nothing is written once the response is done.
		time.Sleep(time.Minute)
		synctest.Wait()
	})
}
