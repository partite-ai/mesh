package google

import (
	"context"
	"net/http/httptest"
	"testing"

	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
)

// toolCallResponse answers with a thought, text and a function call whose
// arguments have several keys and carry a thought signature.
const toolCallResponse = `{"candidates":[{"content":{"role":"model","parts":[
{"text":"I should look it up.","thought":true},
{"text":"Looking it up."},
{"functionCall":{"id":"call_1","name":"lookup","args":{"query":"rows","limit":5,"filters":{"status":"open","owner":"me"}}},"thoughtSignature":"c2ln"}
]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1}}`

func TestPromptBytesAreStable(t *testing.T) {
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
	modeltest.CheckPromptBytesAreStable(t, m, rec, "contents")
}
