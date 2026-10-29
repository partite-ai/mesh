package anthropic

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type toolPart string

func (p toolPart) EncodeMessagePart(enc model.MessagePartEncoder) {
	enc.EncodeToolDefinition(string(p), "the "+string(p)+" tool", nil)
}

type sentRequest struct {
	Tools []struct {
		Name string `json:"name"`
	} `json:"tools"`
	Messages []struct {
		Role    string            `json:"role"`
		Content []json.RawMessage `json:"content"`
	} `json:"messages"`
}

func encodeRequest(t *testing.T, takesToolChanges bool, parts ...model.MessagePart) (sentRequest, bool) {
	t.Helper()
	encoder := partEncoder{takesToolChanges: takesToolChanges}
	for _, part := range parts {
		part.EncodeMessagePart(&encoder)
	}
	params, err := encoder.CreateRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	var sent sentRequest
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	return sent, encoder.addsTools
}

func toolNames(sent sentRequest) string {
	var names []string
	for _, tool := range sent.Tools {
		names = append(names, tool.Name)
	}
	return strings.Join(names, ",")
}

// A tool defined after a user message is added there, with its definition,
// and the tool list is unchanged. Tools defined at the same point share one
// system message.
func TestToolDefinedInTheHistoryIsAddedThere(t *testing.T) {
	sent, adds := encodeRequest(t, true,
		toolPart("search"),
		model.NewUserMessagePart(serializable.VString("hello")),
		toolPart("resize"), toolPart("crop"),
	)
	if !adds {
		t.Error("the request does not report that it adds tools")
	}
	if got := toolNames(sent); got != "search" {
		t.Errorf("tools = %q, want search alone", got)
	}
	if len(sent.Messages) != 2 || sent.Messages[1].Role != "system" {
		t.Fatalf("messages = %+v, want the user message then a system message", sent.Messages)
	}
	if len(sent.Messages[1].Content) != 2 {
		t.Fatalf("system message = %s, want two blocks", sent.Messages[1].Content)
	}
	want := `{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"input_schema":{"type":"object"},"name":"resize","description":"the resize tool"}}}`
	if got := string(sent.Messages[1].Content[0]); got != want {
		t.Errorf("block = %s, want %s", got, want)
	}
}

// A model that takes no tool changes, or a definition that does not follow a
// user message, puts the tool in the tool list.
func TestToolDefinedInTheHistoryFallsBackToTheToolList(t *testing.T) {
	sent, adds := encodeRequest(t, false,
		model.NewUserMessagePart(serializable.VString("hello")),
		toolPart("resize"),
	)
	if adds || toolNames(sent) != "resize" || len(sent.Messages) != 1 {
		t.Errorf("a model without tool changes got an addition: %+v", sent)
	}

	reply := restoredReply(t)
	sent, adds = encodeRequest(t, true,
		model.NewUserMessagePart(serializable.VString("hello")),
		reply,
		toolPart("resize"),
	)
	if adds || toolNames(sent) != "resize" {
		t.Errorf("a definition after the model's reply was added: %+v", sent)
	}
}

func TestTakesToolChanges(t *testing.T) {
	for model, want := range map[string]bool{
		"claude-opus-5-5":          true,
		"claude-opus-4-8":          true,
		"claude-fable-5-1":         true,
		"claude-mythos-5":          true,
		"claude-opus-6":            true,
		"claude-sonnet-5":          false,
		"claude-sonnet-4-6":        false,
		"claude-haiku-4-5":         false,
		"claude-haiku-5":           true,
		"claude-opus-4-7":          false,
		"claude-opus-4-20250514":   false,
		"claude-3-7-sonnet-latest": false,
	} {
		if got := takesToolChanges(model); got != want {
			t.Errorf("takesToolChanges(%q) = %v, want %v", model, got, want)
		}
		if got := RulesFor(model).TakesToolChanges(); got != want {
			t.Errorf("RulesFor(%q).TakesToolChanges() = %v, want %v", model, got, want)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stubModel answers every request with toolCallStream, and records the
// anthropic-beta header of each.
func stubModel(betas *[]string) model.Model {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		*betas = append(*betas, strings.Join(r.Header.Values("anthropic-beta"), ","))
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(toolCallStream)),
			Request:    r,
		}, nil
	})}
	return newModel(&ModelProviderConfig{ApiKey: "k"},
		&model.ProfileConfig{Model: "claude-opus-5-5", MaxTokens: optional.Of(16)},
		model.ModelOptions{},
		option.WithHTTPClient(client), option.WithBaseURL("http://anthropic.test"))
}

// restoredReply is a reply of the model, to put in a history.
func restoredReply(t *testing.T) model.MessagePart {
	t.Helper()
	var betas []string
	parts, err := stubModel(&betas).HandleRequest(context.Background(),
		model.NewRequest(model.NewUserMessagePart(serializable.VString("hello"))))
	if err != nil || len(parts) == 0 {
		t.Fatalf("reply = %v, %v", parts, err)
	}
	return parts[0]
}

// A request that adds a tool carries the beta header.
func TestToolAdditionSendsTheBetaHeader(t *testing.T) {
	var betas []string
	m := stubModel(&betas)

	prompt := []model.MessagePart{toolPart("resize"), model.NewUserMessagePart(serializable.VString("hello"))}
	if _, err := m.HandleRequest(context.Background(), model.NewRequest(prompt...)); err != nil {
		t.Fatal(err)
	}
	withAddition := append(prompt, toolPart("crop"))
	if _, err := m.HandleRequest(context.Background(), model.NewRequest(withAddition...)); err != nil {
		t.Fatal(err)
	}
	if len(betas) != 2 || betas[0] != "" || betas[1] != inlineToolsBeta {
		t.Errorf("anthropic-beta headers = %q, want none then %s", betas, inlineToolsBeta)
	}
}
