package graph

import (
	"context"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A trace is read whole, with every level the query asks for: each request with
// its status and hops, each hop with its messages, and each agent message with
// its model trace.
func TestATraceIsReadWhole(t *testing.T) {
	ctx := context.Background()
	txDB := setupTraceDB(t)
	r := &Resolver{
		db:                         txDB,
		traceQueries:               trace.NewTraceQueries(txDB),
		requestQueries:             trace.NewTraceRequestQueries(txDB),
		hopQueries:                 trace.NewTraceHopQueries(txDB),
		messageQueries:             trace.NewTraceMessageQueries(txDB),
		modelTraceQueries:          trace.NewTraceModelQueries(txDB),
		conversationRequestQueries: conversation.NewConversationRequestQueries(txDB),
		requestOutputQueries:       conversation.NewConversationRequestOutputQueries(txDB),
	}

	type ids struct {
		trace, first, second, firstHop, emptyHop, userMessage, agentMessage, modelTrace string
	}
	var want ids
	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		snap, err := trace.NewTraceSnapshotQueries(txDB).CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
			Name: "snapshot", MeshConfig: []byte(`{}`), Hash: "hash",
		})
		if err != nil {
			return struct{}{}, err
		}
		tr, err := r.traceQueries.CreateTrace(ctx, &trace.TraceCreateParams{ConversationID: "cnv_fromanothermesh", SnapshotID: snap.ID, CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		first, err := r.requestQueries.CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{TraceID: tr.ID, ConversationRequestID: convoruntime.RequestID("crq_first"), CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		second, err := r.requestQueries.CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{TraceID: tr.ID, ConversationRequestID: convoruntime.RequestID("crq_second"), CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		if err := r.requestQueries.SetTraceRequestStatus(ctx, second.ConversationRequestID,
			optional.Of(trace.TraceRequestStatusCancelled), serializable.VString("stopped")); err != nil {
			return struct{}{}, err
		}
		firstHop, err := r.hopQueries.CreateTraceHop(ctx, &trace.TraceHopCreateParams{TraceRequestID: first.ID, LinkID: "start", ActionID: "request", CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		emptyHop, err := r.hopQueries.CreateTraceHop(ctx, &trace.TraceHopCreateParams{TraceRequestID: first.ID, LinkID: "link", ActionID: "action", ParentID: optional.Of(firstHop.ID), CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		parts := serializable.NewMap()
		user, err := r.messageQueries.CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{HopID: firstHop.ID, MessageRole: trace.UserRole, MessageParts: parts, CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		agent, err := r.messageQueries.CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{HopID: firstHop.ID, MessageRole: trace.AgentRole, MessageParts: parts, CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		modelTrace, err := r.modelTraceQueries.CreateTraceModel(ctx, &trace.TraceModelCreateParams{
			TraceMessageID: agent.ID, ProviderType: 1, TimeStart: time.Now(), TimeEnd: time.Now(), ModelName: optional.Of("model"),
			CreatedAt: time.Now(),
		})
		if err != nil {
			return struct{}{}, err
		}
		want = ids{
			trace: tr.ID.ExternalRepresentation(), first: first.ID.ExternalRepresentation(), second: second.ID.ExternalRepresentation(),
			firstHop: firstHop.ID.ExternalRepresentation(), emptyHop: emptyHop.ID.ExternalRepresentation(),
			userMessage: user.ID.ExternalRepresentation(), agentMessage: agent.ID.ExternalRepresentation(),
			modelTrace: modelTrace.ID.ExternalRepresentation(),
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var resp struct {
		Trace struct {
			Requests []struct {
				ID         string
				Status     *string
				StatusData any
				Hops       []struct {
					ID       string
					Messages []struct {
						ID         string
						Role       string
						ModelTrace *struct {
							ID        string
							ModelName string
						}
					}
				}
			}
		}
	}
	graphQLClient(r).MustPost(`query($id: TraceID!) {
		trace(id: $id) {
			requests {
				id status statusData
				hops { id messages { id role modelTrace { id modelName } } }
			}
		}
	}`, &resp, client.Var("id", want.trace))

	requests := resp.Trace.Requests
	if len(requests) != 2 || requests[0].ID != want.first || requests[1].ID != want.second {
		t.Fatalf("requests = %+v, want the two requests in order", requests)
	}
	if requests[0].Status == nil || *requests[0].Status != "ACTIVE" {
		t.Errorf("the first request's status = %v, want ACTIVE", requests[0].Status)
	}
	if requests[1].Status == nil || *requests[1].Status != "CANCELLED" || requests[1].StatusData != "stopped" {
		t.Errorf("the second request's status = %v, %v; want CANCELLED with its output", requests[1].Status, requests[1].StatusData)
	}
	if len(requests[1].Hops) != 0 {
		t.Errorf("the second request has %d hops, want none", len(requests[1].Hops))
	}

	hops := requests[0].Hops
	if len(hops) != 2 || hops[0].ID != want.firstHop || hops[1].ID != want.emptyHop {
		t.Fatalf("hops = %+v, want both hops of the first request in order", hops)
	}
	if len(hops[1].Messages) != 0 {
		t.Errorf("the second hop has %d messages, want none", len(hops[1].Messages))
	}
	messages := hops[0].Messages
	if len(messages) != 2 || messages[0].ID != want.userMessage || messages[1].ID != want.agentMessage {
		t.Fatalf("messages = %+v, want the user and agent messages in order", messages)
	}
	if messages[0].ModelTrace != nil {
		t.Errorf("the user message has a model trace, want none")
	}
	if mt := messages[1].ModelTrace; mt == nil || mt.ID != want.modelTrace || mt.ModelName != "model" {
		t.Errorf("the agent message's model trace = %+v, want %s", mt, want.modelTrace)
	}
}
