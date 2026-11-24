package trace_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func TestTraceRequestPageQueries(t *testing.T) {
	db := setup(t)
	ids := createTraces(t, db, 1, 1, 2)
	for i := range 101 {
		createRequests(t, db, ids[0], fmt.Sprintf("request-%03d", i))
	}
	createRequests(t, db, ids[1], "request-000")
	_, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
		q := trace.NewTraceRequestQueries(db)
		count, err := q.CountRequests(ctx, ids[0])
		if err != nil {
			return struct{}{}, err
		}
		if count != 101 {
			t.Fatalf("request count = %d, want 101", count)
		}
		var after optional.Optional[trace.TraceRequestID]
		var firstID trace.TraceRequestID
		for page := range 3 {
			rows, err := q.FindRequestPage(ctx, ids[0], after, 50)
			if err != nil {
				return struct{}{}, err
			}
			want := 50
			if page == 2 {
				want = 1
			}
			if len(rows) != want {
				t.Fatalf("page %d has %d rows, want %d", page, len(rows), want)
			}
			if page == 0 {
				firstID = rows[0].ID
			}
			index, err := q.CountRequestsBefore(ctx, ids[0], rows[0].ID)
			if err != nil {
				return struct{}{}, err
			}
			if index != page*50 {
				t.Fatalf("page %d starts at %d", page, index)
			}
			after = optional.Of(rows[len(rows)-1].ID)
		}
		first, err := q.FindRequestByIndex(ctx, ids[0], 0)
		if err != nil {
			return struct{}{}, err
		}
		other, err := q.FindRequestByScopedConversationID(ctx, ids[1], "request-000")
		if err != nil {
			return struct{}{}, err
		}
		if first.ID != firstID || other.ID == firstID || other.TraceID != ids[1] {
			t.Fatalf("incorrect scoped request results: first=%+v other=%+v", first, other)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTraceCostTotal(t *testing.T) {
	db := setup(t)
	ids := createTraces(t, db, 1, 1, 1)
	_, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
		traces := trace.NewTraceQueries(db)
		cost, err := traces.FindTraceCostTotal(ctx, ids[0])
		if err != nil {
			return struct{}{}, err
		}
		if cost.CostTotal.HasValue() {
			t.Fatal("empty trace cost must be unavailable")
		}
		now := time.Now()
		req, err := trace.NewTraceRequestQueries(db).CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{TraceID: ids[0], ConversationRequestID: "cost", CreatedAt: now})
		if err != nil {
			return struct{}{}, err
		}
		hop, err := trace.NewTraceHopQueries(db).CreateTraceHop(ctx, &trace.TraceHopCreateParams{TraceRequestID: req.ID, LinkID: "hidden", ActionID: "action", CreatedAt: now})
		if err != nil {
			return struct{}{}, err
		}
		msg, err := trace.NewTraceMessageQueries(db).CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{HopID: hop.ID, MessageRole: trace.AgentRole, MessageParts: serializable.NewMap(), CreatedAt: now})
		if err != nil {
			return struct{}{}, err
		}
		models := trace.NewTraceModelQueries(db)
		for _, amount := range []float64{1.5, 0} {
			_, err := models.CreateTraceModel(ctx, &trace.TraceModelCreateParams{TraceMessageID: msg.ID, TimeStart: now, TimeEnd: now, CreatedAt: now, CostTotal: optional.Of(amount)})
			if err != nil {
				return struct{}{}, err
			}
		}
		cost, err = traces.FindTraceCostTotal(ctx, ids[0])
		if err != nil {
			return struct{}{}, err
		}
		if !cost.CostTotal.HasValue() || cost.CostTotal.Value() != 0 {
			t.Fatalf("latest model's zero cost must be preserved, got %+v", cost)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
