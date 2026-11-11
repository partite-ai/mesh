package openai

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// toolCallResponse answers with reasoning, text and a function call whose
// arguments have several keys.
const toolCallResponse = `{"id":"resp_1","object":"response","created_at":1,"status":"completed","model":"m","output":[
{"id":"rs_1","type":"reasoning","summary":[{"type":"summary_text","text":"I should look it up."}]},
{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"Looking it up.","annotations":[]}]},
{"id":"fc_1","type":"function_call","status":"completed","call_id":"call_1","name":"lookup","arguments":"{\"query\":\"rows\",\"limit\":5,\"filters\":{\"status\":\"open\",\"owner\":\"me\"}}"}
],"parallel_tool_calls":true,"tool_choice":"auto","tools":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}}}`

func TestPromptBytesAreStable(t *testing.T) {
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: toolCallResponse}
	srv := httptest.NewServer(rec)
	defer srv.Close()

	m, err := openAIProvider{baseURL: srv.URL}.NewModel(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")}, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	if err != nil {
		t.Fatal(err)
	}
	modeltest.CheckPromptBytesAreStable(t, m, rec, "input")
}
