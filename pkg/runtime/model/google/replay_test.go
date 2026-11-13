package google

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

// A function call is sent back with the thought signature Gemini put on it, also
// after it was stored, and its result names the function it answers.
func TestAFunctionCallIsReplayedWithItsSignatureAndName(t *testing.T) {
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: toolCallResponse}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		Backend:     genai.BackendGeminiAPI,
		APIKey:      "k",
		HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := &GoogleModel{client: client, conf: &model.ProfileConfig{Model: "m"}}

	question := model.NewUserMessagePart(serializable.VString("hi"))
	reply, err := m.HandleRequest(context.Background(), model.NewRequest(question))
	if err != nil {
		t.Fatal(err)
	}

	for _, stored := range []bool{false, true} {
		history := []model.MessagePart{question}
		for _, part := range reply {
			if stored {
				encoded, err := serde.Encode(part)
				if err != nil {
					t.Fatal(err)
				}
				restored, err := serde.Decode[model.ModelResponsePart](encoded)
				if err != nil {
					t.Fatal(err)
				}
				part = restored
			}
			history = append(history, part)
		}
		history = append(history, model.NewToolOutputPart("call_1", []serializable.Value{serializable.VString("rows")}, false))

		if _, err := m.HandleRequest(context.Background(), model.NewRequest(history...)); err != nil {
			t.Fatal(err)
		}
		var body struct {
			Contents []struct {
				Parts []struct {
					FunctionCall     *struct{ Name string } `json:"functionCall"`
					FunctionResponse *struct{ Name string } `json:"functionResponse"`
					ThoughtSignature string                 `json:"thoughtSignature"`
				} `json:"parts"`
			} `json:"contents"`
		}
		if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
			t.Fatal(err)
		}

		var signature, responseName string
		for _, content := range body.Contents {
			for _, part := range content.Parts {
				if part.FunctionCall != nil {
					signature = part.ThoughtSignature
				}
				if part.FunctionResponse != nil {
					responseName = part.FunctionResponse.Name
				}
			}
		}
		if signature != "c2ln" {
			t.Errorf("stored %v: function call went back with signature %q; want c2ln", stored, signature)
		}
		if responseName != "lookup" {
			t.Errorf("stored %v: function response names %q; want lookup", stored, responseName)
		}
	}
}

// noIDResponse is a reply from a model before Gemini 3: two parallel calls
// with no IDs.
const noIDResponse = `{"candidates":[{"content":{"role":"model","parts":[
{"functionCall":{"name":"lookup","args":{"query":"a"}}},
{"functionCall":{"name":"search","args":{"q":"b"}}}
]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1}}`

// Calls Gemini sent without IDs get IDs of their own, which Gemini never sees.
// Their responses are sent back by name in the order of the calls, whatever order
// the results came in, and a stored reply keeps the same IDs.
func TestCallsWithoutIDsAreAnsweredByNameInCallOrder(t *testing.T) {
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: noIDResponse}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		Backend:     genai.BackendGeminiAPI,
		APIKey:      "k",
		HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := &GoogleModel{client: client, conf: &model.ProfileConfig{Model: "m"}}

	question := model.NewUserMessagePart(serializable.VString("hi"))
	reply, err := m.HandleRequest(context.Background(), model.NewRequest(question))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, part := range reply {
		if call, ok := part.(model.ModelResponsePartToolUse); ok {
			ids = append(ids, call.GetToolCallID())
		}
	}
	if len(ids) != 2 || ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		t.Fatalf("calls got IDs %q; want two distinct IDs", ids)
	}

	var bodies [][]byte
	for _, stored := range []bool{false, true} {
		history := []model.MessagePart{question}
		for _, part := range reply {
			if stored {
				encoded, err := serde.Encode(part)
				if err != nil {
					t.Fatal(err)
				}
				if part, err = serde.Decode[model.ModelResponsePart](encoded); err != nil {
					t.Fatal(err)
				}
			}
			history = append(history, part)
		}
		// The second tool finished first.
		history = append(history,
			model.NewToolOutputPart(ids[1], []serializable.Value{serializable.VString("from search")}, false),
			model.NewToolOutputPart(ids[0], []serializable.Value{serializable.VString("from lookup")}, false))
		if _, err := m.HandleRequest(context.Background(), model.NewRequest(history...)); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, rec.LastBody())
	}
	if string(bodies[0]) != string(bodies[1]) {
		t.Fatalf("a stored reply went back as different bytes:\n%s\n%s", bodies[0], bodies[1])
	}

	var body struct {
		Contents []struct {
			Parts []struct {
				FunctionCall     *struct{ ID, Name string } `json:"functionCall"`
				FunctionResponse *struct {
					ID, Name string
					Response map[string]any
				} `json:"functionResponse"`
			} `json:"parts"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(bodies[0], &body); err != nil {
		t.Fatal(err)
	}
	var calls, responses []string
	for _, content := range body.Contents {
		for _, part := range content.Parts {
			if c := part.FunctionCall; c != nil {
				if c.ID != "" {
					t.Errorf("call %s went to Gemini with the generated ID %q", c.Name, c.ID)
				}
				calls = append(calls, c.Name)
			}
			if r := part.FunctionResponse; r != nil {
				if r.ID != "" {
					t.Errorf("response %s went to Gemini with the generated ID %q", r.Name, r.ID)
				}
				// The output is in a tag naming the call by the ID mesh made
				// for it, which is not sent to Gemini.
				output := r.Response["output"].(string)
				if _, inner, ok := strings.Cut(output, ">"); ok {
					output = strings.TrimSuffix(inner, "</tool_call_results>")
				}
				responses = append(responses, r.Name+"="+output)
			}
		}
	}
	if want := "lookup,search"; strings.Join(calls, ",") != want {
		t.Errorf("calls went back as %v; want %s", calls, want)
	}
	if want := "lookup=from lookup,search=from search"; strings.Join(responses, ",") != want {
		t.Errorf("responses went back as %v; want %s", responses, want)
	}
}
