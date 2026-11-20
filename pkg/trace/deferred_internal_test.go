package trace

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func TestDeferredUserMessageKeepsToolURLs(t *testing.T) {
	provider := &recordingProvider{}
	ctx := WithHopID(WithProvider(context.Background(), provider), "hop-1")
	deferred := Defer(ctx)
	toolURL := &url.URL{Scheme: "task", Path: "/preferences"}
	AddUserMessage(deferred.Context(ctx), UserMessage{
		Parts: []model.MessagePart{model.NewToolDefinitionPart("preferences", "Ask preferences", nil)},
		Tools: map[string]*externaltool.Definition{"preferences": {URL: toolURL}},
	})
	toolURL.Path = "/changed"
	if len(provider.messages) != 0 {
		t.Fatal("message saved before flush")
	}
	deferred.Flush(ctx)
	if len(provider.messages) != 1 {
		t.Fatalf("messages = %d", len(provider.messages))
	}
	value, err := serializable.ToRawDeserializedJSON(provider.messages[0].parts)
	if err != nil {
		t.Fatal(err)
	}
	def := value.(map[string]any)["tool_definitions"].([]any)[0].(map[string]any)
	if def["tool_url"] != "task:///preferences" {
		t.Fatalf("definition = %#v", def)
	}
}

type recordedMessage struct {
	id    EncodedTraceMessageID
	hopID EncodedTraceHopID
	role  trace.TraceRole
	parts serializable.Value
}

// recordingProvider keeps the messages and model traces written to it. It
// fails to write a message with the role refusedRole.
type recordingProvider struct {
	refusedRole trace.TraceRole
	messages    []recordedMessage
	modelTraces []EncodedTraceMessageID
	modelRecord *ModelTraceRecord
}

func (p *recordingProvider) createTraceMessage(_ context.Context, hopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, _ bool, _ optional.Optional[string]) (EncodedTraceMessageID, error) {
	if role == p.refusedRole {
		return "", errors.New("the trace store is unreachable")
	}
	id := EncodedTraceMessageID(fmt.Sprintf("msg-%d", len(p.messages)+1))
	p.messages = append(p.messages, recordedMessage{id: id, hopID: hopID, role: role, parts: parts})
	return id, nil
}

func (p *recordingProvider) createModelTrace(_ context.Context, record *ModelTraceRecord) error {
	p.modelTraces = append(p.modelTraces, record.TraceMessageID)
	p.modelRecord = record
	return nil
}

func (p *recordingProvider) startTrace(context.Context, string, *MeshSnapshot) error { return nil }

func (p *recordingProvider) createTraceRequest(context.Context, string, convoruntime.RequestID) (EncodedTraceRequestID, error) {
	return "", nil
}

func (p *recordingProvider) setRequestStatus(context.Context, convoruntime.RequestID, trace.TraceRequestStatus, serializable.Value) error {
	return nil
}

func (p *recordingProvider) createRootHop(context.Context, EncodedTraceRequestID, string, string) (EncodedTraceHopID, error) {
	return "", nil
}

func (p *recordingProvider) createTraceHop(context.Context, EncodedTraceHopID, convoruntime.RequestID, string, string) (EncodedTraceHopID, error) {
	return "", nil
}

func (p *recordingProvider) createTraceHopCheckpoint(context.Context, EncodedTraceHopID, checkpoint.ID) error {
	return nil
}

func (p *recordingProvider) findHopByCheckpoint(context.Context, checkpoint.ID) (EncodedTraceHopID, error) {
	return "", nil
}

// A model call traced while deferred is written only when it is flushed, to
// the hop it was deferred from, with its model trace on the agent message.
func TestADeferredModelCallIsWrittenWhenFlushed(t *testing.T) {
	provider := &recordingProvider{}
	ctx := WithHopID(WithProvider(context.Background(), provider), "hop-1")
	deferred := Defer(ctx)

	callCtx := AgentStart(deferred.Context(context.Background()))
	AddUserMessage(callCtx, UserMessage{Parts: []model.MessagePart{model.NewUserMessagePart(serializable.VString("hello?"))}})
	in, out, total := int64(10), int64(2), int64(12)
	cost := .01
	SetModelUsage(callCtx, model.ModelUsage{
		ModelName: "test-model",
		Usage:     model.Usage{InputTokens: &in, OutputTokens: &out, TotalTokens: &total},
		Cost:      &model.CostBreakdown{Version: 1, Currency: "USD", Status: model.CostComplete, TotalUSD: &cost},
	})
	AgentEnd(callCtx, nil)

	if len(provider.messages) != 0 || len(provider.modelTraces) != 0 {
		t.Fatalf("the call was written before it was flushed: %+v %v", provider.messages, provider.modelTraces)
	}

	deferred.Flush(ctx)
	if len(provider.messages) != 2 {
		t.Fatalf("messages = %+v, want the user and agent messages", provider.messages)
	}
	user, agent := provider.messages[0], provider.messages[1]
	if user.role != trace.UserRole || agent.role != trace.AgentRole {
		t.Errorf("roles = %s, %s", user.role, agent.role)
	}
	if user.hopID != "hop-1" || agent.hopID != "hop-1" {
		t.Errorf("hops = %s, %s, want hop-1", user.hopID, agent.hopID)
	}
	if len(provider.modelTraces) != 1 || provider.modelTraces[0] != agent.id {
		t.Errorf("model traces = %v, want one on %s", provider.modelTraces, agent.id)
	}
	if provider.modelRecord == nil || provider.modelRecord.TokensTotal.Value() != 12 || provider.modelRecord.CostTotal.Value() != cost || !provider.modelRecord.CostBreakdown.HasValue() || !provider.modelRecord.Metadata.HasValue() {
		t.Fatalf("deferred model usage or cost lost: %#v", provider.modelRecord)
	}

	deferred.Flush(ctx)
	if len(provider.messages) != 2 {
		t.Errorf("a second flush wrote the call again")
	}
}

// A conversation that is not traced defers nothing.
func TestDeferringWithoutAProviderTracesNothing(t *testing.T) {
	deferred := Defer(context.Background())
	callCtx := AgentStart(deferred.Context(context.Background()))
	AgentEnd(callCtx, nil)

	provider := &recordingProvider{}
	deferred.Flush(WithProvider(context.Background(), provider))
	if len(provider.messages) != 0 {
		t.Errorf("messages = %+v, want none", provider.messages)
	}
}

// A deferred message that fails to be written does not stop the rest, and the
// model trace on it is skipped.
func TestAFailedDeferredWriteSkipsOnlyWhatDependsOnIt(t *testing.T) {
	provider := &recordingProvider{refusedRole: trace.AgentRole}
	ctx := WithHopID(WithProvider(context.Background(), provider), "hop-1")
	deferred := Defer(ctx)

	callCtx := AgentStart(deferred.Context(context.Background()))
	AddUserMessage(callCtx, UserMessage{Parts: []model.MessagePart{model.NewUserMessagePart(serializable.VString("hello?"))}})
	SetModelUsage(callCtx, model.ModelUsage{ModelName: "test-model"})
	AgentEnd(callCtx, nil)
	nextCallCtx := AgentStart(deferred.Context(context.Background()))
	AddUserMessage(nextCallCtx, UserMessage{Parts: []model.MessagePart{model.NewUserMessagePart(serializable.VString("again?"))}})

	deferred.Flush(ctx)
	if len(provider.messages) != 2 || provider.messages[0].role != trace.UserRole || provider.messages[1].role != trace.UserRole {
		t.Errorf("messages = %+v, want both user messages", provider.messages)
	}
	if len(provider.modelTraces) != 0 {
		t.Errorf("model traces = %v, want none on the message that failed", provider.modelTraces)
	}
}
