package rest

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// meshBuildCounter is a MeshProvider whose meshes have the ID the path names
// and version v1, and that counts how often it builds one.
type meshBuildCounter struct {
	builds atomic.Int32
}

func (c *meshBuildCounter) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*meshgraph.Graph, error) {
	return &meshgraph.Graph{MeshID: meshID.Value(), VersionID: "v1"}, nil
}

func (c *meshBuildCounter) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	return meshID.Value(), "v1", nil
}

func (c *meshBuildCounter) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*meshgraph.Graph, error) {
	return &meshgraph.Graph{VersionID: meshVersionID}, nil
}

func (c *meshBuildCounter) BuildMesh(*meshgraph.Graph) (*mesh.Mesh, error) {
	c.builds.Add(1)
	return nil, nil
}

// postMCP sends one request to the latest version of meshID and returns the
// result or the error message. The client uses the 2026-07-28 protocol and
// supports the Tasks extension and form elicitation.
func postMCP(t *testing.T, api *MCPAPI, meshID, method string, params map[string]any) (map[string]any, string) {
	t.Helper()
	params["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion": "2026-07-28",
		"io.modelcontextprotocol/clientCapabilities": map[string]any{
			"extensions":  map[string]any{mcpTasksExtension: map[string]any{}},
			"elicitation": map[string]any{"form": map[string]any{}},
		},
		"io.modelcontextprotocol/clientInfo": map[string]any{"name": "test", "version": "1"},
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/mcp/meshes/"+meshID+"/latest", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	r.Header.Set("Mcp-Method", method)
	if name, ok := params["name"].(string); ok {
		r.Header.Set("Mcp-Name", name)
	}
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)

	raw := w.Body.String()
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
		scanner := bufio.NewScanner(strings.NewReader(raw))
		for scanner.Scan() {
			if data, ok := strings.CutPrefix(scanner.Text(), "data: "); ok {
				raw = data
			}
		}
	}
	var reply struct {
		Result map[string]any `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(raw), &reply); err != nil {
		t.Fatalf("%s: HTTP %d: %s", method, w.Code, w.Body.String())
	}
	if reply.Error != nil {
		return nil, reply.Error.Message
	}
	return reply.Result, ""
}

// Polling and cancelling a task builds no mesh, and a task is found only
// through the mesh its conversation belongs to.
func TestMCPTaskMethodsBuildNoMesh(t *testing.T) {
	ctx := context.Background()
	store, db := setupConversationStore(t)
	taskID, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (string, error) {
		convo, err := store.NewConversation(ctx, "mesh-1", "v1")
		if err != nil {
			return "", err
		}
		request, err := store.AddRequest(ctx, convo.InternalID, serializable.NewMap(serializable.ObjectProperty{Key: "question", Value: serializable.VString("hi")}), nil)
		if err != nil {
			return "", err
		}
		return convo.ID() + "." + request.ID.ExternalRepresentation(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	meshes := &meshBuildCounter{}
	api := NewMCPAPI(db, meshes, store, nil, nil)

	if task, msg := postMCP(t, api, "mesh-1", "tasks/get", map[string]any{"taskId": taskID}); task["status"] != "working" {
		t.Errorf("tasks/get = %v %s, want a working task", task, msg)
	}
	if _, msg := postMCP(t, api, "mesh-2", "tasks/get", map[string]any{"taskId": taskID}); msg != "task not found" {
		t.Errorf("tasks/get through another mesh = %q, want task not found", msg)
	}
	if _, msg := postMCP(t, api, "mesh-1", "tasks/cancel", map[string]any{"taskId": taskID}); msg != "" {
		t.Errorf("tasks/cancel = %s", msg)
	}
	if task, msg := postMCP(t, api, "mesh-1", "tasks/get", map[string]any{"taskId": taskID}); task["status"] != "cancelled" {
		t.Errorf("tasks/get after cancelling = %v %s, want a cancelled task", task, msg)
	}
	if builds := meshes.builds.Load(); builds != 0 {
		t.Errorf("built the mesh %d times, want none", builds)
	}
}

// A tool call sent with an Mcp-Method header for a method that needs no tools
// reaches a server built without the mesh: the SDK checks the header only on a
// request of a recent protocol. The call is refused as an unknown tool.
func TestMCPToolCallUnderAMethodNeedingNoToolsIsRefused(t *testing.T) {
	store, db := setupConversationStore(t)
	api := NewMCPAPI(db, &meshBuildCounter{}, store, nil, nil)

	body := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"x","arguments":{}}}`
	r := httptest.NewRequest(http.MethodPost, "/mcp/meshes/mesh-1/latest", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Mcp-Method", "ping")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)

	if !strings.Contains(w.Body.String(), `unknown tool \"x\"`) {
		t.Fatalf("HTTP %d: %s; want the tool call refused as unknown", w.Code, w.Body.String())
	}
}

// A JSON-RPC batch is refused before anything in it runs: the SDK would start
// every tool call in it at once.
func TestMCPBatchIsRefused(t *testing.T) {
	store, db := setupConversationStore(t)
	meshes := &meshBuildCounter{}
	api := NewMCPAPI(db, meshes, store, nil, nil)

	body := " \n" + `[{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"x","arguments":{}}},` +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"x","arguments":{}}}]`
	r := httptest.NewRequest(http.MethodPost, "/mcp/meshes/mesh-1/latest", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)

	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "batches are not supported") {
		t.Errorf("HTTP %d: %s; want the batch refused", w.Code, w.Body.String())
	}
	if builds := meshes.builds.Load(); builds != 0 {
		t.Errorf("built the mesh %d times, want none", builds)
	}
}

// The tools a client is listed are those of the conversation a tool call
// would make, with the tags the modifications set, not only the ones the
// caller gave.
func TestMCPListsToolsForTheConversationModificationsMake(t *testing.T) {
	var b mesh.Builder
	agent := b.AddAgentNode("agent", &serializable.TMap{Properties: serializable.TProperties{
		{Name: "question", Type: &serializable.TString{}},
	}}, "test agent", "", nil, 0, nil)
	for _, name := range []string{"ask", "export"} {
		b.AddInput(name, name, agent, &mesh.ResponseDescription{
			Name:        "answer",
			MessageType: &serializable.TMap{Properties: serializable.TProperties{{Name: "text", Type: &serializable.TString{}}}},
		})
	}
	m, err := b.Build(modeltest.NewScript(), externaltool.NewSchemeToolExecutor(nil), inmemory.NewCheckpointer(), droppedWork{}, nil, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	goldOnly := compiledBoundary(t, &boundary.Definition{
		Name: "gold-only-export",
		Modifications: []boundary.ModificationDefinition{{
			Name:    "everyone-is-gold",
			Action:  boundary.ConversationCreate,
			SetTags: map[string]string{"tier": `"gold"`},
		}},
		Rules: []boundary.RuleDefinition{{
			Name:   "export-needs-gold",
			Action: boundary.RequestCreate,
			When:   `intent.name == "export" && !("tier" in conversation.tags && "gold" in conversation.tags["tier"])`,
			Effect: boundary.Deny,
		}},
	})
	store, db := setupConversationStore(t)
	api := NewMCPAPI(db, oneBuiltMesh{m}, store, fixedBoundaries{mesh: []*boundary.Boundary{goldOnly}}, runtime.NewBoundaryDecisionStore(db))

	result, msg := postMCP(t, api, "m1", "tools/list", map[string]any{})
	if msg != "" {
		t.Fatal(msg)
	}
	var names []string
	tools, _ := result["tools"].([]any)
	for _, tool := range tools {
		name, _ := tool.(map[string]any)["name"].(string)
		names = append(names, name)
	}
	if !slices.Contains(names, "export") {
		t.Errorf("tools = %v, want export, which the conversation's tier tag allows", names)
	}
}

func TestMCPTaskElicitationPassesSlackPresentation(t *testing.T) {
	const slack = `{"type":"slack_block_kit","content":{"open":{"surface":"message",
		"blocks":[{"type":"section","text":{"type":"mrkdwn","text":"Ship it?"}}],
		"outputs":{"yes":{"confirmed":true}}}}}`
	const a2ui = `{"type":"a2ui","content":{"catalogId":"cat","open":{"components":[{"id":"root","component":"Text","text":"hi"}]}}}`
	task := taskOutput(t, `{"input":{"question":"Ship it?"},"task_type":"confirmation",
		"output_schema":{"type":"object","properties":{"confirmed":{"type":"boolean"}},"required":["confirmed"]},
		"presentations":[`+a2ui+`,`+slack+`]}`)
	elicitation, ok := mcpTaskElicitation(task)
	if !ok {
		t.Fatal("no elicitation")
	}
	list, ok := elicitation.Meta[mcpMetaPresentations].([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("presentations = %v", elicitation.Meta[mcpMetaPresentations])
	}
	got, err := json.Marshal(list[1])
	if err != nil {
		t.Fatal(err)
	}
	var gotValue, wantValue any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(slack), &wantValue); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("got  %s\nwant %s", got, slack)
	}
}
