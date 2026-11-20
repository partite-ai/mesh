package trace_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
	"github.com/pressly/goose/v3"
)

func TestTraceModelUsageRoundTrip(t *testing.T) {
	db := setup(t)
	ids := createTraces(t, db, 1, 1, 1)
	_, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
		request, err := trace.NewTraceRequestQueries(db).CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{TraceID: ids[0], ConversationRequestID: "usage", CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		hop, err := trace.NewTraceHopQueries(db).CreateTraceHop(ctx, &trace.TraceHopCreateParams{TraceRequestID: request.ID, LinkID: "link", ActionID: "action", CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		message, err := trace.NewTraceMessageQueries(db).CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{HopID: hop.ID, MessageRole: trace.AgentRole, MessageParts: serializable.NewMap(), CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		raw := json.RawMessage(`{ "version": 1, "extra": true }`)
		params := &trace.TraceModelCreateParams{TraceMessageID: message.ID, ProviderType: configuration.ModelProviderType(1), TimeStart: time.Now(), TimeEnd: time.Now(), TokensIn: optional.Of(160), TokensOut: optional.Of(30), TokensTotal: optional.Of(190), TokensUncachedIn: optional.Of(100), TokensCacheRead: optional.Of(40), TokensCacheWrite: optional.Of(20), TokensReasoning: optional.Of(10), CostTotal: optional.Of(0.0), Metadata: optional.Of(raw), CostBreakdown: optional.Of(json.RawMessage(`null`)), CreatedAt: time.Now()}
		q := trace.NewTraceModelQueries(db)
		if _, err := q.CreateTraceModel(ctx, params); err != nil {
			return struct{}{}, err
		}
		got, err := q.FindByTraceMessageID(ctx, message.ID)
		if err != nil {
			return struct{}{}, err
		}
		if !got.TokensTotal.HasValue() || got.TokensTotal.Value() != 190 || got.TokensUncachedIn.Value() != 100 || got.TokensCacheRead.Value() != 40 || got.TokensCacheWrite.Value() != 20 || got.TokensReasoning.Value() != 10 || !got.CostTotal.HasValue() || got.CostTotal.Value() != 0 || string(got.Metadata.Value()) != string(raw) || !got.CostBreakdown.HasValue() || string(got.CostBreakdown.Value()) != "null" {
			t.Fatalf("nullable fields failed round-trip: %#v", got)
		}
		oldMessage, err := trace.NewTraceMessageQueries(db).CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{HopID: hop.ID, MessageRole: trace.AgentRole, MessageParts: serializable.NewMap(), CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		if _, err := q.CreateTraceModel(ctx, &trace.TraceModelCreateParams{TraceMessageID: oldMessage.ID, TimeStart: time.Now(), TimeEnd: time.Now(), CreatedAt: time.Now()}); err != nil {
			return struct{}{}, err
		}
		old, err := q.FindByTraceMessageID(ctx, oldMessage.ID)
		if err != nil {
			return struct{}{}, err
		}
		if old.TokensTotal.HasValue() || old.CostTotal.HasValue() || old.Metadata.HasValue() || old.CostBreakdown.HasValue() {
			t.Fatal("omitted fields did not persist as SQL NULL")
		}
		otherHop, err := trace.NewTraceHopQueries(db).CreateTraceHop(ctx, &trace.TraceHopCreateParams{TraceRequestID: request.ID, LinkID: "other", ActionID: "action", CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		otherMessage, err := trace.NewTraceMessageQueries(db).CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{HopID: otherHop.ID, MessageRole: trace.AgentRole, MessageParts: serializable.NewMap(), CreatedAt: time.Now()})
		if err != nil {
			return struct{}{}, err
		}
		if _, err := q.CreateTraceModel(ctx, &trace.TraceModelCreateParams{TraceMessageID: otherMessage.ID, TimeStart: time.Now(), TimeEnd: time.Now(), CreatedAt: time.Now()}); err != nil {
			return struct{}{}, err
		}
		models, err := q.FindByHopID(ctx, hop.ID)
		if err != nil {
			return struct{}{}, err
		}
		found := map[trace.TraceMessageID]bool{}
		for _, model := range models {
			found[model.TraceMessageID] = true
		}
		if len(models) != 2 || !found[message.ID] || !found[oldMessage.ID] {
			t.Fatalf("unexpected models for hop: %#v", models)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTraceUsageMigrationPreservesRows(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/migration.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, os.DirFS("migrations/sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 20261010000001); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO trace_model(trace_message_id,provider_type,time_start,time_end,tokens_in,tokens_out,model_name,usage,created_at) VALUES(1,1,'2026-10-01','2026-10-01',3,7,'old','{"legacy":true}','2026-10-01')`); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		var s string
		if err := db.QueryRow(`SELECT json_array(id,trace_message_id,provider_type,time_start,time_end,tokens_in,tokens_out,model_name,config,usage,created_at) FROM trace_model`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var nulls bool
	if err := db.QueryRow(`SELECT tokens_total IS NULL AND tokens_uncached_in IS NULL AND tokens_cache_read IS NULL AND tokens_cache_write IS NULL AND tokens_reasoning IS NULL AND cost_total IS NULL AND metadata IS NULL AND cost_breakdown IS NULL FROM trace_model`).Scan(&nulls); err != nil {
		t.Fatal(err)
	}
	if !nulls || snapshot() != before {
		t.Fatal("migration changed existing values")
	}
	if _, err := db.Exec(`UPDATE trace_model SET tokens_total=-1`); err == nil {
		t.Fatal("negative count accepted")
	}
	if _, err := db.Exec(`UPDATE trace_model SET cost_total=-1`); err == nil {
		t.Fatal("negative cost accepted")
	}
	if _, err := provider.DownTo(t.Context(), 20261010000001); err != nil {
		t.Fatal(err)
	}
	if snapshot() != before {
		t.Fatal("rollback changed legacy fields")
	}
	if _, err := db.Exec(`SELECT tokens_total FROM trace_model`); err == nil {
		t.Fatal("rollback retained new column")
	}
}
