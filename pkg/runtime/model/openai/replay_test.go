package openai

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

// A function call is sent back as the API returned it, with its item ID, status
// and the arguments as the model wrote them, also after it was stored.
func TestAFunctionCallIsReplayedAsReturned(t *testing.T) {
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: toolCallResponse}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	m, err := openAIProvider{baseURL: srv.URL}.NewModel(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")}, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	if err != nil {
		t.Fatal(err)
	}

	question := model.NewUserMessagePart(serializable.VString("hi"))
	reply, err := m.HandleRequest(context.Background(), model.NewRequest(question))
	if err != nil {
		t.Fatal(err)
	}

	for _, stored := range []bool{false, true} {
		history := []model.MessagePart{question}
		for _, part := range reply {
			if stored {
				part = restore(t, part)
			}
			history = append(history, part)
		}
		call := sentFunctionCall(t, m, rec, history)
		if call["id"] != "fc_1" || call["status"] != "completed" || call["call_id"] != "call_1" {
			t.Errorf("stored %v: function call went back as %v", stored, call)
		}
		if want := `{"query":"rows","limit":5,"filters":{"status":"open","owner":"me"}}`; call["arguments"] != want {
			t.Errorf("stored %v: arguments went back as %v; want %s", stored, call["arguments"], want)
		}
	}
}

// A call stored before items were kept is rebuilt from its fields.
func TestAFunctionCallStoredWithoutItsItemIsRebuilt(t *testing.T) {
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: toolCallResponse}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	m, err := openAIProvider{baseURL: srv.URL}.NewModel(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")}, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	if err != nil {
		t.Fatal(err)
	}

	old, err := modelResponseToolCallSerde{}.Decode(serializable.NewMap(
		serializable.ObjectProperty{Key: "id", Value: serializable.VString("call_9")},
		serializable.ObjectProperty{Key: "name", Value: serializable.VString("lookup")},
		serializable.ObjectProperty{Key: "input", Value: serializable.NewMap(serializable.ObjectProperty{Key: "query", Value: serializable.VString("rows")})},
	))
	if err != nil {
		t.Fatal(err)
	}
	call := sentFunctionCall(t, m, rec, []model.MessagePart{model.NewUserMessagePart(serializable.VString("hi")), old})
	if call["call_id"] != "call_9" || call["name"] != "lookup" || call["arguments"] != `{"query":"rows"}` {
		t.Errorf("function call went back as %v", call)
	}
}

func restore(t *testing.T, part model.ModelResponsePart) model.ModelResponsePart {
	t.Helper()
	encoded, err := serde.Encode(part)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := serde.Decode[model.ModelResponsePart](encoded)
	if err != nil {
		t.Fatal(err)
	}
	return restored
}

// sentFunctionCall sends a history and returns the function call item of the
// request body.
func sentFunctionCall(t *testing.T, m model.Model, rec *modeltest.RequestRecorder, history []model.MessagePart) map[string]any {
	t.Helper()
	if _, err := m.HandleRequest(context.Background(), model.NewRequest(history...)); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Input []map[string]any `json:"input"`
	}
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}
	for _, item := range body.Input {
		if item["type"] == "function_call" {
			return item
		}
	}
	t.Fatalf("no function call in %s", rec.LastBody())
	return nil
}
