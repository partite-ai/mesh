package mesh_test

import (
	"context"
	"errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgtrace "github.com/partite-ai/mesh/pkg/trace"
)

var errToolsUnavailable = errors.New("the MCP server's authorization has lapsed")

type unavailableTools struct{}

func (unavailableTools) PrepareAgentContext(context.Context, conversation.Conversation, conversation.RequestID) (agentcontext.Context, error) {
	return unavailableTools{}, nil
}

func (unavailableTools) ToolDefinitions(context.Context) ([]*externaltool.Definition, error) {
	return nil, errToolsUnavailable
}

func (unavailableTools) ContextParts(context.Context, serializable.Value) ([]model.MessagePart, error) {
	return nil, nil
}

// TestAnAgentThatFailsBeforeTheModelIsCalledTracesWhy has an agent whose
// tools can't be listed. The request fails without calling the model, and
// the agent's part of the trace holds the error.
func TestAnAgentThatFailsBeforeTheModelIsCalledTracesWhy(t *testing.T) {
	traces := pkgtrace.NewMemoryProvider()
	ctx := pkgtrace.WithProvider(context.Background(), traces)
	convo := &taskTraceConversation{testConversation: newTestConversation()}
	var b mesh.Builder
	oneAgent(&b, unavailableTools{})
	dispatcher := inmemory.NewDispatcher()
	m, err := b.Build(modeltest.NewScript(), externaltool.NewSchemeToolExecutor(nil), inmemory.NewCheckpointer(), dispatcher, nil, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	runner := inmemory.NewRunner(dispatcher, func(context.Context, string) (conversation.Conversation, *mesh.Mesh, error) { return convo, m, nil })
	id, err := m.Request(ctx, convo, "ask", serializable.NewMap())
	if err != nil {
		t.Fatal(err)
	}
	runner.Drain(ctx)
	if !convo.ended(id) {
		t.Fatalf("request did not end; outputs = %#v", convo.outputs[id])
	}
	var traced []pkgtrace.RecordedMessage
	for _, message := range traces.Messages() {
		if message.Role == trace.AgentRole {
			traced = append(traced, message)
		}
	}
	if len(traced) != 1 || !traced[0].IsError || !traced[0].ErrorMessage.HasValue() || traced[0].ErrorMessage.Value() != errToolsUnavailable.Error() {
		t.Fatalf("agent trace messages = %#v, want one error %q", traced, errToolsUnavailable)
	}
}
