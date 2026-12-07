package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/stretchr/testify/assert"
)

// Both clients read the same task after the agent calls review_spend. Only
// the model is scripted. The task tool fills the forms and stores the task.
func TestTaskPresentationsThroughConversationAPIAndMCP(t *testing.T) {
	store, db := setupConversationStore(t)
	m, runner := spendReviewMesh(t, store)
	decisions := runtime.NewBoundaryDecisionStore(db)
	api := NewConversationAPI(db, oneBuiltMesh{m}, store, nil, fixedBoundaries{}, decisions)
	mcp := NewMCPAPI(db, oneBuiltMesh{m}, store, fixedBoundaries{}, decisions)

	const body = `{"mesh":{"id":"m1","latest":true},"input":{"question":"Review Q3 spend."}}`
	r := httptest.NewRequest(http.MethodPost, "/conversations", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	var created struct {
		ID      string
		Request struct{ ID string }
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil ||
		created.ID == "" || created.Request.ID == "" {
		t.Fatalf("POST /conversations: HTTP %d: %s", w.Code, w.Body)
	}

	// Run the queued steps synchronously until the task waits for user input.
	_, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
		runner.Drain(ctx)
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	path := "/conversations/" + created.ID + "/requests/" + created.Request.ID
	w = httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	var request struct {
		Status string
		Tasks  []struct {
			ID, Kind   string
			ClientTask struct {
				Name          string
				Presentations json.RawMessage
			} `json:"client_task"`
		}
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &request) != nil ||
		request.Status != "waiting" || len(request.Tasks) != 1 {
		t.Fatalf("GET %s: HTTP %d: %s", path, w.Code, w.Body)
	}
	open := request.Tasks[0]
	if open.ID == "" || open.Kind != "client_task" || open.ClientTask.Name != "review_spend" {
		t.Fatalf("unexpected task: %s", w.Body)
	}
	assert.JSONEq(t, spendReviewPresentations, string(open.ClientTask.Presentations), "conversation API presentations")

	// The MCP task identifies the request. Its input request identifies the
	// open client task by the same ID the conversation API returned.
	taskID := created.ID + "." + created.Request.ID
	result, msg := postMCP(t, mcp, "m1", "tasks/get", map[string]any{"taskId": taskID})
	if msg != "" || result["taskId"] != taskID || result["status"] != "input_required" {
		t.Fatalf("tasks/get = %s %s, want input_required", jsonOf(result), msg)
	}
	inputs, _ := result["inputRequests"].(map[string]any)
	input, _ := inputs[open.ID].(map[string]any)
	params, _ := input["params"].(map[string]any)
	if len(inputs) != 1 || input["method"] != "elicitation/create" || params["mode"] != "form" {
		t.Fatalf("want a form elicitation for task %s, got %s", open.ID, jsonOf(inputs))
	}
	meta, _ := params["_meta"].(map[string]any)
	assert.JSONEq(t, spendReviewPresentations, jsonOf(meta["ai.partite/presentations"]), "MCP presentations")
}

func spendReviewMesh(t *testing.T, store *runtime.ConversationStore) (*mesh.Mesh, *inmemory.Runner) {
	t.Helper()
	defs := []task.TaskDefinition{spendReviewTask(t)}
	tools := (&boundary.ConversationScope{}).ContextProvider(nil, task.NewConfiguredToolsProvider(defs))
	executor := externaltool.NewSchemeToolExecutor(map[string]externaltool.ToolExecutor{"task": task.NewToolHandler(defs)})
	var b mesh.Builder
	agent := b.AddAgentNode("agent", answerType("question"), "test agent", "", nil, 0, tools)
	b.AddInput("ask", "ask", agent, &mesh.ResponseDescription{Name: "answer", MessageType: answerType("text")})

	category := func(name string, amount int64) serializable.VMap {
		return serializable.NewMap(
			serializable.ObjectProperty{Key: "name", Value: serializable.VString(name)},
			serializable.ObjectProperty{Key: "amount", Value: serializable.VInt(amount)},
		)
	}
	script := modeltest.NewScript(modeltest.Respond(modeltest.Call("review-1", "review_spend",
		serializable.ObjectProperty{Key: "summary", Value: serializable.VString("Q3 spend is 8% under budget.")},
		serializable.ObjectProperty{Key: "categories", Value: serializable.NewList(category("Travel", 1200), category("Software", 800))},
	)))
	dispatcher := inmemory.NewDispatcher()
	m, err := b.Build(script, executor, store.Checkpointer(), dispatcher, nil, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	runner := inmemory.NewRunner(dispatcher, func(ctx context.Context, id string) (conversation.Conversation, *mesh.Mesh, error) {
		convo, err := store.Get(ctx, id)
		return convo, m, err
	})
	return m, runner
}

func spendReviewTask(t *testing.T) task.TaskDefinition {
	t.Helper()
	category := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "name", Type: &serializable.TString{}, Required: true},
		{Name: "amount", Type: &serializable.TNumber[serializable.VInt]{}, Required: true},
	}}
	input := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "summary", Type: &serializable.TString{}, Required: true},
		{Name: "categories", Type: &serializable.TList{Items: category}, Required: true},
	}}
	output := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "approved", Type: &serializable.TBool{}, Required: true},
		{Name: "note", Type: &serializable.TString{}},
		{Name: "summary", Type: &serializable.TString{}},
	}}
	forms := []task.UIForm{
		{Type: task.UIFormTypeA2UI, Definition: `{"open": {
			"components": [
				{"id":"root","component":"Column","children":["summary","approve"]},
				{"id":"summary","component":"Text","text":"Spend review"},
				{"id":"approve","component":"Button","child":"label","action":{"event":{"name":"approve","context":{"approved":true}}}},
				{"id":"label","component":"Text","text":"Approve"}],
			"overlays":{"summary":{"/text":"input.summary"}}
		}}`},
		{Type: task.UIFormTypeSlackBlockKit, Definition: `{"open": {
			"surface":"message",
			"blocks":[
				{"type":"section","block_id":"summary","text":{"type":"mrkdwn","text":"Spend review"}},
				{"type":"data_visualization","block_id":"spend","title":"Spend by category","chart":{
					"type":"bar","series":[{"name":"Spend","data":[{"label":"Category","value":0}]}],
					"axis_config":{"categories":["Category"],"y_label":"USD"}}},
				{"type":"input","block_id":"note","optional":true,"label":{"type":"plain_text","text":"Note"},
					"element":{"type":"plain_text_input","action_id":"note"}},
				{"type":"actions","block_id":"decide","elements":[
					{"type":"button","action_id":"approve","text":{"type":"plain_text","text":"Approve"}}]}],
			"overlays":{
				"summary":{"/text/text":"input.summary"},
				"spend":{"/chart/axis_config/categories":"input.categories.map(c, c.name)",
					"/chart/series":"[{'name':'Spend','data':input.categories.map(c, {'label':c.name,'value':c.amount})}]"}},
			"outputs":{"approve":{"approved":true,"note":{"$action_id":"note"},"summary":{"$cel":"input.summary"}}}
		}}`},
	}
	if err := task.ValidateUIForms(forms, input, output); err != nil {
		t.Fatal(err)
	}
	return task.TaskDefinition{
		Name: "review_spend", Description: "Review spending by category",
		InputMessageType: messagetype.MessageTypeFromSerializableType(input), OutputType: output, UIForms: forms,
	}
}

const spendReviewPresentations = `[
	{"type":"a2ui","content":{"catalogId":"https://a2ui.org/specification/v0_9/basic_catalog.json","open":{
		"components":[
			{"id":"root","component":"Column","children":["summary","approve"]},
			{"id":"summary","component":"Text","text":"Q3 spend is 8% under budget."},
			{"id":"approve","component":"Button","child":"label","action":{"event":{"name":"approve","context":{"approved":true}}}},
			{"id":"label","component":"Text","text":"Approve"}]}}},
	{"type":"slack_block_kit","content":{"open":{
		"surface":"message",
		"blocks":[
			{"type":"section","block_id":"summary","text":{"type":"mrkdwn","text":"Q3 spend is 8% under budget."}},
			{"type":"data_visualization","block_id":"spend","title":"Spend by category","chart":{
				"type":"bar","series":[{"name":"Spend","data":[{"label":"Travel","value":1200},{"label":"Software","value":800}]}],
				"axis_config":{"categories":["Travel","Software"],"y_label":"USD"}}},
			{"type":"input","block_id":"note","optional":true,"label":{"type":"plain_text","text":"Note"},
				"element":{"type":"plain_text_input","action_id":"note"}},
			{"type":"actions","block_id":"decide","elements":[
				{"type":"button","action_id":"approve","text":{"type":"plain_text","text":"Approve"}}]}],
		"outputs":{"approve":{"approved":true,"note":{"$action_id":"note"},"summary":"Q3 spend is 8% under budget."}}}}}
]`
