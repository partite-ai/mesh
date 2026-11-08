package openaicompatible

import (
	"net/http/httptest"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
)

// toolCallResponse answers with reasoning, text and a tool call whose
// arguments have several keys.
const toolCallResponse = `{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"Looking it up.","reasoning_content":"I should look it up.","tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"query\":\"rows\",\"limit\":5,\"filters\":{\"status\":\"open\",\"owner\":\"me\"}}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`

func TestPromptBytesAreStable(t *testing.T) {
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: toolCallResponse}
	srv := httptest.NewServer(rec)
	defer srv.Close()

	m := NewChatModel(srv.URL+"/v1", "", nil, false, &model.ProfileConfig{Model: "m"}, model.ModelOptions{})
	modeltest.CheckPromptBytesAreStable(t, m, rec, "messages")
}
