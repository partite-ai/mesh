package trace_test

import (
	"context"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
)

// SQLite receives UTC timestamps even when the source time zone changes offset.
func TestRequestMessageTimestampOrder(t *testing.T) {
	db := setup(t)
	traceID := createTraces(t, db, 1, 1, 1)[0]
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	before := time.Date(2026, 11, 1, 8, 40, 0, 123999999, time.UTC).In(zone)
	after := time.Date(2026, 11, 1, 9, 5, 0, 456999999, time.UTC).In(zone)
	_, err = tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
		request, err := trace.NewTraceRequestQueries(db).CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{
			TraceID: traceID, ConversationRequestID: "timestamp-order", CreatedAt: before,
		})
		if err != nil {
			return struct{}{}, err
		}
		hop, err := trace.NewTraceHopQueries(db).CreateTraceHop(ctx, &trace.TraceHopCreateParams{
			TraceRequestID: request.ID, LinkID: "root", ActionID: "action", CreatedAt: before,
		})
		if err != nil {
			return struct{}{}, err
		}
		for row, err := range db.Query(ctx, `SELECT MAX(created_at) IS NULL FROM trace_message WHERE hop_id = ?`, int64(hop.ID)) {
			if err != nil {
				return struct{}{}, err
			}
			var unavailable int64
			if err := row.Scan(&unavailable); err != nil {
				return struct{}{}, err
			}
			if unavailable != 1 {
				t.Error("no messages must produce a null latest timestamp")
			}
		}
		for i, at := range []time.Time{before, after} {
			_, err := trace.NewTraceMessageQueries(db).CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{
				HopID: hop.ID, MessageRole: trace.AgentRole, MessageParts: serializable.NewMap(), CreatedAt: at,
			})
			if err != nil {
				return struct{}{}, err
			}
			if i == 0 {
				for row, err := range db.Query(ctx, `SELECT MAX(created_at) FROM trace_message WHERE hop_id = ?`, int64(hop.ID)) {
					if err != nil {
						return struct{}{}, err
					}
					var latest time.Time
					if err := row.Scan(&latest); err != nil {
						return struct{}{}, err
					}
					if latest.UnixMilli()-request.CreatedAt.UnixMilli() != 0 {
						t.Error("matching timestamps must have a zero duration")
					}
				}
			}
		}
		for row, err := range db.Query(ctx, `SELECT MAX(created_at) FROM trace_message WHERE hop_id = ?`, int64(hop.ID)) {
			if err != nil {
				return struct{}{}, err
			}
			var latest time.Time
			if err := row.Scan(&latest); err != nil {
				return struct{}{}, err
			}
			if got, want := latest.UnixMilli()-request.CreatedAt.UnixMilli(), after.UnixMilli()-before.UnixMilli(); got != want {
				t.Errorf("duration = %d ms, want %d ms", got, want)
			}
		}
		durations, err := trace.NewTraceRequestQueries(db).FindRequestDurations(ctx, traceID, &trace.TraceRequestLookupParams{RequestIDs: modelg.InValues{int64(request.ID)}})
		if err != nil {
			return struct{}{}, err
		}
		if len(durations) != 1 || !durations[0].LatestMessageAt.HasValue() || durations[0].LatestMessageAt.Value().UnixMilli() != after.UnixMilli() {
			t.Fatalf("unexpected duration timestamps: %+v", durations)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
