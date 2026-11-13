package mesh_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/boundary"
	tracedb "github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

type taskTraceConversation struct {
	*testConversation
	token serializable.Value
}

func (*taskTraceConversation) TracingEnabled() bool { return true }
func (c *taskTraceConversation) UpdateRequest(ctx context.Context, id conversation.RequestID, fn conversation.RequestUpdater) error {
	return c.testConversation.UpdateRequest(ctx, id, func(ctx context.Context, r conversation.Request) error {
		return fn(ctx, &taskTraceRequest{Request: r, convo: c})
	})
}

type taskTraceRequest struct {
	conversation.Request
	convo *taskTraceConversation
}

func (r *taskTraceRequest) AddTask(ctx context.Context, data, token serializable.Value) error {
	r.convo.token = token
	return r.Request.AddTask(ctx, data, token)
}

type taskTraceMessage struct {
	hop   trace.EncodedTraceHopID
	role  tracedb.TraceRole
	parts serializable.Value
}
type taskTraceRemote struct {
	mu          sync.Mutex
	next        int
	checkpoints map[checkpoint.ID]trace.EncodedTraceHopID
	messages    []taskTraceMessage
}

var _ trace.TraceRemote = (*taskTraceRemote)(nil)

func (*taskTraceRemote) StartTrace(context.Context, string, string) error { return nil }
func (*taskTraceRemote) SetRequestStatus(context.Context, conversation.RequestID, tracedb.TraceRequestStatus, serializable.Value) error {
	return nil
}
func (*taskTraceRemote) CreateModelTrace(context.Context, *trace.ModelTraceRecord) error { return nil }
func (r *taskTraceRemote) CreateTraceRequest(context.Context, string, conversation.RequestID) (trace.EncodedTraceRequestID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	return trace.EncodedTraceRequestID(fmt.Sprintf("request-%d", r.next)), nil
}
func (r *taskTraceRemote) CreateRootHop(context.Context, trace.EncodedTraceRequestID, string, string) (trace.EncodedTraceHopID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	return trace.EncodedTraceHopID(fmt.Sprintf("hop-%d", r.next)), nil
}
func (r *taskTraceRemote) CreateTraceHop(ctx context.Context, _ trace.EncodedTraceHopID, _ conversation.RequestID, link, action string) (trace.EncodedTraceHopID, error) {
	return r.CreateRootHop(ctx, "", link, action)
}
func (r *taskTraceRemote) CreateTraceHopCheckpoint(_ context.Context, hop trace.EncodedTraceHopID, cp checkpoint.ID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checkpoints[cp] = hop
	return nil
}
func (r *taskTraceRemote) FindHopByCheckpoint(_ context.Context, cp checkpoint.ID) (trace.EncodedTraceHopID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	hop, ok := r.checkpoints[cp]
	if !ok {
		return "", sql.ErrNoRows
	}
	return hop, nil
}
func (r *taskTraceRemote) CreateTraceMessage(_ context.Context, hop trace.EncodedTraceHopID, role tracedb.TraceRole, parts serializable.Value, _ bool, _ optional.Optional[string]) (trace.EncodedTraceMessageID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, taskTraceMessage{hop, role, parts})
	return trace.EncodedTraceMessageID(fmt.Sprintf("message-%d", len(r.messages))), nil
}
func (r *taskTraceRemote) snapshot() []taskTraceMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]taskTraceMessage(nil), r.messages...)
}

func TestUserTaskTraceKeepsQuestionAndResumedAnswerOnSameHop(t *testing.T) {
	remote := &taskTraceRemote{checkpoints: make(map[checkpoint.ID]trace.EncodedTraceHopID)}
	ctx := trace.WithProvider(context.Background(), trace.NewRemoteProvider(remote))
	convo := &taskTraceConversation{testConversation: newTestConversation()}
	defs := []task.TaskDefinition{{Name: "collect_trip_preferences", Description: "Collect trip preferences",
		InputMessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{AdditionalProperties: optional.Of(true)}),
		OutputType:       &serializable.TMap{AdditionalProperties: optional.Of(true)},
	}}
	script := modeltest.NewScript(
		respond(call("preferences-1", "collect_trip_preferences", serializable.ObjectProperty{Key: "question", Value: serializable.VString("What is your budget?")})),
		respond(answer("Trip budget is 2000")),
	)
	var b mesh.Builder
	oneAgent(&b, (&boundary.ConversationScope{}).ContextProvider(nil, task.NewConfiguredToolsProvider(defs)))
	dispatcher := inmemory.NewDispatcher()
	m, err := b.Build(script, externaltool.NewSchemeToolExecutor(map[string]externaltool.ToolExecutor{"task": task.NewToolHandler(defs)}), inmemory.NewCheckpointer(), dispatcher, nil, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	runner := inmemory.NewRunner(dispatcher, func(context.Context, string) (conversation.Conversation, *mesh.Mesh, error) { return convo, m, nil })
	id, err := m.Request(ctx, convo, "ask", serializable.NewMap(serializable.ObjectProperty{Key: "question", Value: serializable.VString("Plan a trip")}))
	if err != nil {
		t.Fatal(err)
	}
	runner.Drain(ctx)
	if convo.ended(id) || convo.token == nil {
		t.Fatalf("expected suspended task; outputs = %#v", convo.outputs[id])
	}
	token, err := checkpoint.ResumeTokenFrom(convo.token)
	if err != nil {
		t.Fatal(err)
	}
	response := externaltool.ResumeResponse{Value: serializable.NewMap(serializable.ObjectProperty{Key: "budget", Value: serializable.VInt(2000)})}
	if err := m.Resume(ctx, convo, token, response); err != nil {
		t.Fatal(err)
	}
	runner.Drain(ctx)
	if got := convo.response(id); got != `{"text":"Trip budget is 2000"}` {
		t.Fatalf("response = %s", got)
	}
	if err := m.Resume(ctx, convo, token, response); !errors.Is(err, checkpoint.ErrNotDue) {
		t.Fatalf("second resume = %v", err)
	}
	var callHop, resultHop trace.EncodedTraceHopID
	foundDefinition := false
	for _, message := range remote.snapshot() {
		value, err := serializable.ToRawDeserializedJSON(message.parts)
		if err != nil {
			t.Fatal(err)
		}
		parts := value.(map[string]any)
		if definitions, ok := parts["tool_definitions"].([]any); ok {
			for _, item := range definitions {
				def := item.(map[string]any)
				if def["name"] == "collect_trip_preferences" {
					if def["tool_url"] != "task:///collect_trip_preferences" {
						t.Fatalf("definition = %#v", def)
					}
					foundDefinition = true
				}
			}
		}
		if calls, ok := parts["tool_uses"].([]any); ok {
			for _, item := range calls {
				use := item.(map[string]any)
				if use["call_id"] == "preferences-1" {
					callHop = message.hop
					if use["input"].(map[string]any)["question"] != "What is your budget?" {
						t.Fatalf("call = %#v", use)
					}
				}
			}
		}
		if outputs, ok := parts["tool_outputs"].([]any); ok {
			for _, item := range outputs {
				output := item.(map[string]any)
				if output["call_id"] == "preferences-1" {
					resultHop = message.hop
					raw, err := serializable.ReadRawDeserializedJSON(output["output"])
					if err != nil {
						t.Fatal(err)
					}
					encoded, err := serializable.AppendRawJSON(nil, raw)
					if err != nil {
						t.Fatal(err)
					}
					if string(encoded) != `[{"budget":2000}]` || output["is_error"] != false {
						t.Fatalf("output = %#v", output)
					}
				}
			}
		}
	}
	if !foundDefinition || callHop == "" || callHop != resultHop {
		t.Fatalf("definition=%v, call hop=%s, result hop=%s", foundDefinition, callHop, resultHop)
	}
}
