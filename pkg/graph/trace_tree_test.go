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

// A selected request is read with the levels the query asks for.
func TestTraceRequestDetails(t *testing.T) {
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
			CreatedAt: time.Now(), CostTotal: optional.Of(0.25), TokensIn: optional.Of(12), TokensOut: optional.Of(4), TokensUncachedIn: optional.Of(7), TokensCacheRead: optional.Of(5), TokensCacheWrite: optional.Of(0), TokensReasoning: optional.Of(2),
		})
		if err != nil {
			return struct{}{}, err
		}
		extra, err := r.messageQueries.CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{HopID: firstHop.ID, MessageRole: trace.AgentRole, MessageParts: parts, CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		_, err = r.modelTraceQueries.CreateTraceModel(ctx, &trace.TraceModelCreateParams{TraceMessageID: extra.ID, ProviderType: 1, TimeStart: time.Now(), TimeEnd: time.Now(), CreatedAt: time.Now(), TokensIn: optional.Of(3), TokensOut: optional.Of(1)})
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

	type tokenCounts struct{ Input, Output, Total, Uncached, CacheRead, CacheWrite, Reasoning *int }
	type requestDetails struct {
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
	var resp struct {
		First  requestDetails
		Second requestDetails
	}
	graphQLClient(r).MustPost(`query($first: TraceRequestID!, $second: TraceRequestID!) {
		first: traceRequest(requestID: $first) {
				id status statusData
				hops { id messages { id role modelTrace { id modelName } } }
		}
		second: traceRequest(requestID: $second) {
			id status statusData
			hops { id messages { id role modelTrace { id modelName } } }
		}
	}`, &resp, client.Var("first", want.first), client.Var("second", want.second))

	var summary struct {
		Trace struct {
			CostTotal        *float64
			RequestSummaries struct {
				TotalCount int
				Edges      []struct {
					Node struct {
						ID         string
						Index      int
						DurationMs *float64
						CostTotal  *float64
						Tokens     *tokenCounts
					}
					Cursor string
				}
				PageInfo struct {
					HasNextPage bool
					EndCursor   *string
				}
			}
		}
	}
	graphQLClient(r).MustPost(`query($id: TraceID!) {
		trace(id: $id) { costTotal requestSummaries(first: 1) { totalCount edges { node { id index durationMs costTotal tokens { input output total uncached cacheRead cacheWrite reasoning } } cursor } pageInfo { hasNextPage endCursor } } }
	}`, &summary, client.Var("id", want.trace))
	page := summary.Trace.RequestSummaries
	if page.TotalCount != 2 || len(page.Edges) != 1 || page.Edges[0].Node.ID != want.first || page.Edges[0].Node.Index != 0 || !page.PageInfo.HasNextPage || page.Edges[0].Node.DurationMs == nil {
		t.Fatalf("unexpected request summary page: %+v", page)
	}
	if summary.Trace.CostTotal == nil || *summary.Trace.CostTotal != 0.25 {
		t.Fatalf("unexpected cost: %v", summary.Trace.CostTotal)
	}
	if page.Edges[0].Node.CostTotal == nil || *page.Edges[0].Node.CostTotal != 0.25 {
		t.Fatalf("unexpected summary cost: %v", page.Edges[0].Node.CostTotal)
	}
	tokens := page.Edges[0].Node.Tokens
	if tokens == nil || tokens.Input == nil || *tokens.Input != 15 || tokens.Output == nil || *tokens.Output != 5 || tokens.Total != nil || tokens.Uncached == nil || *tokens.Uncached != 7 || tokens.CacheRead == nil || *tokens.CacheRead != 5 || tokens.CacheWrite == nil || *tokens.CacheWrite != 0 || tokens.Reasoning == nil || *tokens.Reasoning != 2 {
		t.Fatalf("unexpected summary tokens: %+v", tokens)
	}
	var secondPage struct {
		Trace struct {
			RequestSummaries struct {
				Edges []struct {
					Node struct {
						ID        string
						Index     int
						CostTotal *float64
						Tokens    *tokenCounts
					}
				}
				PageInfo struct {
					HasPreviousPage bool
					HasNextPage     bool
				}
			}
		}
	}
	graphQLClient(r).MustPost(`query($id: TraceID!, $after: String) { trace(id: $id) { requestSummaries(first: 1, after: $after) { edges { node { id index costTotal tokens { input } } } pageInfo { hasPreviousPage hasNextPage } } } }`, &secondPage, client.Var("id", want.trace), client.Var("after", page.Edges[0].Cursor))
	if got := secondPage.Trace.RequestSummaries; len(got.Edges) != 1 || got.Edges[0].Node.ID != want.second || got.Edges[0].Node.Index != 1 || got.Edges[0].Node.CostTotal != nil || got.Edges[0].Node.Tokens != nil || !got.PageInfo.HasPreviousPage || got.PageInfo.HasNextPage {
		t.Fatalf("unexpected second page: %+v", got)
	}
	var single struct {
		TraceRequest *struct {
			ID        string
			CostTotal *float64
			Tokens    *tokenCounts
			Hops      []struct{ ID string }
		}
	}
	graphQLClient(r).MustPost(`query($id: TraceRequestID!) { traceRequest(requestID: $id) { id costTotal tokens { input output total uncached cacheRead cacheWrite reasoning } hops { id } } }`, &single, client.Var("id", want.first))
	if single.TraceRequest == nil || single.TraceRequest.ID != want.first || len(single.TraceRequest.Hops) != 2 {
		t.Fatalf("unexpected individual request: %+v", single.TraceRequest)
	}
	if single.TraceRequest.Tokens == nil || single.TraceRequest.Tokens.Input == nil || *single.TraceRequest.Tokens.Input != 15 || single.TraceRequest.Tokens.Total != nil {
		t.Fatalf("unexpected request tokens: %+v", single.TraceRequest.Tokens)
	}
	if single.TraceRequest.CostTotal == nil || *single.TraceRequest.CostTotal != 0.25 {
		t.Fatalf("unexpected request cost: %+v", single.TraceRequest)
	}
	var byConversation struct{ TraceRequest *struct{ ID string } }
	graphQLClient(r).MustPost(`query($trace: TraceID!, $id: String!) { traceRequest(traceID: $trace, conversationRequestID: $id) { id } }`, &byConversation, client.Var("trace", want.trace), client.Var("id", "crq_second"))
	if byConversation.TraceRequest == nil || byConversation.TraceRequest.ID != want.second {
		t.Fatalf("unexpected conversation request lookup: %+v", byConversation)
	}
	var byIndex struct{ TraceRequest *struct{ ID string } }
	graphQLClient(r).MustPost(`query($trace: TraceID!) { traceRequest(traceID: $trace, index: 1) { id } }`, &byIndex, client.Var("trace", want.trace))
	if byIndex.TraceRequest == nil || byIndex.TraceRequest.ID != want.second {
		t.Fatalf("unexpected index lookup: %+v", byIndex)
	}
	for _, query := range []string{
		`{ trace(id: "` + want.trace + `") { requests { id } } }`,
		`{ traceRequest(index: 0) { id } }`,
		`{ traceRequest { id } }`,
		`{ trace(id: "` + want.trace + `") { requestSummaries(first: 51) { totalCount } } }`,
		`{ trace(id: "` + want.trace + `") { requestSummaries(first: 0) { totalCount } } }`,
	} {
		var invalid any
		if err := graphQLClient(r).Post(query, &invalid); err == nil {
			t.Errorf("invalid query was accepted: %s", query)
		}
	}

	requests := []requestDetails{resp.First, resp.Second}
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
	if len(messages) != 3 || messages[0].ID != want.userMessage || messages[1].ID != want.agentMessage {
		t.Fatalf("messages = %+v, want the user and agent messages in order", messages)
	}
	if messages[0].ModelTrace != nil {
		t.Errorf("the user message has a model trace, want none")
	}
	if mt := messages[1].ModelTrace; mt == nil || mt.ID != want.modelTrace || mt.ModelName != "model" {
		t.Errorf("the agent message's model trace = %+v, want %s", mt, want.modelTrace)
	}
}
