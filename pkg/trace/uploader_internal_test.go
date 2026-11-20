package trace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/modelg"
	_ "modernc.org/sqlite"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	tracemigrations "github.com/partite-ai/mesh/pkg/datastore/trace/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
)

var registerStdlibOnce sync.Once

// openTraceDB opens a migrated trace database.
func openTraceDB(t *testing.T) (*tx.DB, changenotifier.ChangeNotifier) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)
	dbURL := "file:" + t.TempDir() + "/trace.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := tracemigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatal(err)
	}
	migrator.Close()
	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize:    4,
		PrepareConn: pkgsqlite.InitConnection(pkgsqlite.ConfigureConnection, pkgsqlite.RegisterCustomFunctions),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	return tx.NewDB(txp), txp.ChangeNotifier()
}

func inTx(t *testing.T, ctx context.Context, db *tx.DB, fn func(ctx context.Context)) {
	t.Helper()
	if _, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		fn(ctx)
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func testSnapshot() *MeshSnapshot {
	return &MeshSnapshot{
		ID:             configuration.MeshID(7).Encode(),
		Name:           "support",
		VersionID:      configuration.MeshVersionID(8).Encode(),
		VersionOrdinal: 2,
		ModelSetID:     configuration.ModelSetID(9).Encode(),
		Agents:         []AgentSnapshot{},
		Inputs:         []InputSnapshot{},
		Links:          []LinkSnapshot{},
	}
}

// cloudSender applies uploads to a second database, as the cloud does, and
// answers an upload sent again with what it answered the first time.
type cloudSender struct {
	db       *tx.DB
	sent     []Upload
	answered map[string]*UploadResult
	// loseResponse applies the next upload and then fails, as if its
	// response were lost.
	loseResponse bool
	// fail fails each upload without applying it.
	fail bool
}

func (c *cloudSender) SendUpload(ctx context.Context, upload *Upload) (*UploadResult, error) {
	sent := *upload
	if upload.Trace != nil {
		uploadedTrace := *upload.Trace
		sent.Trace = &uploadedTrace
	}
	c.sent = append(c.sent, sent)
	if c.fail {
		return nil, errors.New("the cloud is down")
	}
	if result, ok := c.answered[upload.UploadKey]; ok {
		return result, nil
	}
	result, err := tx.DoTx(ctx, c.db, nil, func(ctx context.Context) (*UploadResult, error) {
		_, result, err := ApplyUpload(ctx, c.db, upload)
		return result, err
	})
	if err != nil {
		return nil, err
	}
	c.answered[upload.UploadKey] = result
	if c.loseResponse {
		c.loseResponse = false
		return nil, errors.New("the connection was reset")
	}
	return result, nil
}

// textPart is text a model answered.
type textPart string

func (p textPart) GetText() string { return string(p) }

func (p textPart) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(p)
}

// recordRequest records a request of a conversation: its root hop and the
// user's message, a hop to an agent that answers with a model trace, and how
// the request ended.
func recordRequest(t *testing.T, ctx context.Context, db *tx.DB, conversationID string, requestID conversation.RequestID) {
	t.Helper()
	inTx(t, ctx, db, func(ctx context.Context) {
		start := checkpoint.ID(string(requestID) + "-start")
		AddRequest(ctx, conversationID, requestID, start, serializable.VString("hello"))
		ctx = AddHop(ctx, start, requestID, "link_1", "action_1")
		ctx = AgentStart(ctx)
		SetModelConfig(ctx, model.ProviderTypeAnthropic, map[string]any{"model": "m"})
		in, out, total := int64(12), int64(3), .25
		SetModelUsage(ctx, model.ModelUsage{
			ModelName: "m", Usage: model.Usage{InputTokens: &in, OutputTokens: &out}, RawUsage: []byte(`{"vendor":12}`),
			Cost: &model.CostBreakdown{
				Version: 1, Currency: "USD", Status: model.CostComplete, Source: "modelcatalog.LookupCosts", PricingModelID: "m",
				KnownSubtotalUSD: total, TotalUSD: &total,
				Components: []model.CostComponent{{Kind: "input", Tokens: 12, USDPerToken: total / 12, AmountUSD: total}},
			},
		})
		AgentEnd(ctx, []model.ModelResponsePart{textPart("hi")})
		EndRequest(ctx, requestID, trace.TraceRequestStatusFailed, serializable.VString("it broke"))
	})
}

type storedTrace struct {
	trace    *trace.Trace
	requests []*trace.TraceRequest
	hops     []*trace.TraceHop
	messages []*trace.TraceMessage
	models   []*trace.TraceModel
}

func readTrace(t *testing.T, ctx context.Context, db *tx.DB, conversationID string) *storedTrace {
	t.Helper()
	stored, err := tx.DoTx(ctx, db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*storedTrace, error) {
		traceRow, err := trace.NewTraceQueries(db).FindTraceByConversationID(ctx, conversationID)
		if err != nil {
			return nil, err
		}
		stored := &storedTrace{trace: traceRow}
		if stored.requests, err = trace.NewTraceRequestQueries(db).FindByTraceID(ctx, traceRow.ID); err != nil {
			return nil, err
		}
		if stored.hops, err = trace.NewTraceHopQueries(db).FindByTraceID(ctx, traceRow.ID); err != nil {
			return nil, err
		}
		if stored.messages, err = trace.NewTraceMessageQueries(db).FindByTraceID(ctx, traceRow.ID); err != nil {
			return nil, err
		}
		if stored.models, err = trace.NewTraceModelQueries(db).FindByTraceID(ctx, traceRow.ID); err != nil {
			return nil, err
		}
		return stored, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

// checkSameTrace checks that the cloud has the trace as the mesh recorded it,
// with the times it was recorded.
func checkSameTrace(t *testing.T, local, cloud *storedTrace) {
	t.Helper()
	if !cloud.trace.CreatedAt.Equal(local.trace.CreatedAt) {
		t.Errorf("the trace was created at %s in the cloud, %s on the mesh", cloud.trace.CreatedAt, local.trace.CreatedAt)
	}
	if len(cloud.requests) != len(local.requests) || len(cloud.hops) != len(local.hops) ||
		len(cloud.messages) != len(local.messages) || len(cloud.models) != len(local.models) {
		t.Fatalf("the cloud has %d requests, %d hops, %d messages and %d models; the mesh %d, %d, %d and %d",
			len(cloud.requests), len(cloud.hops), len(cloud.messages), len(cloud.models),
			len(local.requests), len(local.hops), len(local.messages), len(local.models))
	}
	for i, request := range local.requests {
		if cloud.requests[i].ConversationRequestID != request.ConversationRequestID || cloud.requests[i].Status != request.Status ||
			!cloud.requests[i].CreatedAt.Equal(request.CreatedAt) {
			t.Errorf("request %d is %+v in the cloud, %+v on the mesh", i, cloud.requests[i], request)
		}
	}
	cloudHopIndex := map[trace.TraceHopID]int{}
	localHopIndex := map[trace.TraceHopID]int{}
	for i := range local.hops {
		cloudHopIndex[cloud.hops[i].ID], localHopIndex[local.hops[i].ID] = i, i
	}
	for i, hop := range local.hops {
		got := cloud.hops[i]
		if got.LinkID != hop.LinkID || got.ActionID != hop.ActionID || !got.CreatedAt.Equal(hop.CreatedAt) ||
			got.ParentID.HasValue() != hop.ParentID.HasValue() ||
			hop.ParentID.HasValue() && cloudHopIndex[got.ParentID.Value()] != localHopIndex[hop.ParentID.Value()] {
			t.Errorf("hop %d is %+v in the cloud, %+v on the mesh", i, got, hop)
		}
	}
	for i, message := range local.messages {
		got := cloud.messages[i]
		if got.MessageRole != message.MessageRole || got.IsError != message.IsError || got.ErrorMessage != message.ErrorMessage ||
			!got.CreatedAt.Equal(message.CreatedAt) || encodeValue(t, got.MessageParts) != encodeValue(t, message.MessageParts) {
			t.Errorf("message %d is %+v in the cloud, %+v on the mesh", i, got, message)
		}
	}
	for i, m := range local.models {
		got := cloud.models[i]
		if got.ProviderType != m.ProviderType || got.ModelName != m.ModelName || !got.CreatedAt.Equal(m.CreatedAt) ||
			!got.TimeStart.Equal(m.TimeStart) || !got.TimeEnd.Equal(m.TimeEnd) ||
			got.TokensIn != m.TokensIn || got.TokensOut != m.TokensOut || got.TokensTotal != m.TokensTotal ||
			got.TokensUncachedIn != m.TokensUncachedIn || got.TokensCacheRead != m.TokensCacheRead ||
			got.TokensCacheWrite != m.TokensCacheWrite || got.TokensReasoning != m.TokensReasoning || got.CostTotal != m.CostTotal ||
			string(got.Config.Value()) != string(m.Config.Value()) || string(got.Usage.Value()) != string(m.Usage.Value()) ||
			string(got.Metadata.Value()) != string(m.Metadata.Value()) || string(got.CostBreakdown.Value()) != string(m.CostBreakdown.Value()) {
			t.Errorf("model trace %d is %+v in the cloud, %+v on the mesh", i, got, m)
		}
	}
	for i, request := range local.requests {
		if encodeValue(t, cloud.requests[i].StatusData) != encodeValue(t, request.StatusData) {
			t.Errorf("request %d ended with %s in the cloud, %s on the mesh", i, encodeValue(t, cloud.requests[i].StatusData), encodeValue(t, request.StatusData))
		}
	}
}

func encodeValue(t *testing.T, value serializable.Value) string {
	t.Helper()
	if value == nil {
		return ""
	}
	encoded, err := serializable.AppendValueJSON(nil, value)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// A mesh that uploads automatically sends each step's rows as it records
// them. The first upload of a trace names its snapshot, and sends it when the
// cloud doesn't have it. Later uploads refer to the rows sent before by the
// IDs the cloud gave them.
func TestUploaderSendsWhatIsRecorded(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloudDB, _ := openTraceDB(t)
	cloud := &cloudSender{db: cloudDB, answered: map[string]*UploadResult{}}
	snapshot := testSnapshot()
	ctx = WithProvider(ctx, NewDBProvider(local, true))
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", snapshot) })
	recordRequest(t, ctx, local, "conversation_1", "request_1")
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() {
		t.Fatalf("an upload failed: %+v", cloud.sent)
	}
	if len(cloud.sent) != 2 || len(cloud.sent[0].Trace.Snapshot) != 0 || len(cloud.sent[1].Trace.Snapshot) == 0 {
		t.Fatalf("the first upload wasn't sent once without its snapshot and again with it: %+v", cloud.sent)
	}
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), readTrace(t, ctx, cloudDB, "conversation_1"))

	recordRequest(t, ctx, local, "conversation_1", "request_2")
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() {
		t.Fatalf("an upload failed: %+v", cloud.sent)
	}
	if last := cloud.sent[len(cloud.sent)-1]; last.Trace != nil {
		t.Errorf("a later upload started the trace again: %+v", last)
	}
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), readTrace(t, ctx, cloudDB, "conversation_1"))

	// A second conversation on the same mesh version names the snapshot the
	// cloud now has, and doesn't send it.
	sentBefore := len(cloud.sent)
	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_2", snapshot) })
	recordRequest(t, ctx, local, "conversation_2", "request_3")
	uploader.uploadReady(ctx)
	if len(cloud.sent) != sentBefore+1 || len(cloud.sent[sentBefore].Trace.Snapshot) != 0 {
		t.Errorf("the second conversation's upload was %+v", cloud.sent[sentBefore:])
	}
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_2"), readTrace(t, ctx, cloudDB, "conversation_2"))
}

// When the response to an upload is lost, the upload is sent again with the
// same rows and key, so the cloud doesn't write the rows twice, even though
// more rows were recorded in between.
func TestUploaderResendsAnUploadWhoseResponseWasLost(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloudDB, _ := openTraceDB(t)
	cloud := &cloudSender{db: cloudDB, answered: map[string]*UploadResult{}, loseResponse: true}
	snapshot := testSnapshot()
	ctx = WithProvider(ctx, NewDBProvider(local, true))
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", snapshot) })
	recordRequest(t, ctx, local, "conversation_1", "request_1")
	traceID := readTrace(t, ctx, local, "conversation_1").trace.ID
	if err := uploader.uploadTrace(ctx, traceID); err == nil {
		t.Fatal("the upload whose response was lost succeeded")
	}
	recordRequest(t, ctx, local, "conversation_1", "request_2")
	if err := uploader.uploadTrace(ctx, traceID); err != nil {
		t.Fatal(err)
	}
	first, again := cloud.sent[len(cloud.sent)-2], cloud.sent[len(cloud.sent)-1]
	if again.UploadKey != first.UploadKey || len(again.Rows) != len(first.Rows) {
		t.Errorf("the upload sent again has key %s and %d rows, the lost one %s and %d", again.UploadKey, len(again.Rows), first.UploadKey, len(first.Rows))
	}
	uploader.uploadReady(ctx)
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), readTrace(t, ctx, cloudDB, "conversation_1"))
}

// A trace the cloud deleted stays deleted: the mesh deletes its copy, and
// later requests in the conversation aren't traced.
func TestUploaderDeletesATraceTheCloudDeleted(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloudDB, _ := openTraceDB(t)
	cloud := &cloudSender{db: cloudDB, answered: map[string]*UploadResult{}}
	snapshot := testSnapshot()
	ctx = WithProvider(ctx, NewDBProvider(local, true))
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", snapshot) })
	recordRequest(t, ctx, local, "conversation_1", "request_1")
	uploader.uploadReady(ctx)
	cloudTrace := readTrace(t, ctx, cloudDB, "conversation_1").trace
	inTx(t, ctx, cloudDB, func(ctx context.Context) {
		if err := trace.NewTraceQueries(cloudDB).DeleteTrace(ctx, cloudTrace.ID); err != nil {
			t.Fatal(err)
		}
	})

	recordRequest(t, ctx, local, "conversation_1", "request_2")
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() {
		t.Fatal("the upload of a trace the cloud deleted failed")
	}
	_, err := tx.DoTx(ctx, local, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*trace.Trace, error) {
		return trace.NewTraceQueries(local).FindTraceByConversationID(ctx, "conversation_1")
	})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the mesh kept the trace the cloud deleted (%v)", err)
	}
	if _, err := tx.DoTx(ctx, cloudDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*trace.Trace, error) {
		return trace.NewTraceQueries(cloudDB).FindTraceByConversationID(ctx, "conversation_1")
	}); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("the cloud has the trace it deleted again (%v)", err)
	}
}

// A mesh that uploads manually queues nothing as it records. Queuing a
// conversation queues its rows, parents first, and then they are sent.
func TestQueueUploadsQueuesWhatWasRecorded(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloudDB, _ := openTraceDB(t)
	cloud := &cloudSender{db: cloudDB, answered: map[string]*UploadResult{}}
	snapshot := testSnapshot()
	ctx = WithProvider(ctx, NewDBProvider(local, false))
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", snapshot) })
	recordRequest(t, ctx, local, "conversation_1", "request_1")
	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_2", snapshot) })
	uploader.uploadReady(ctx)
	if len(cloud.sent) != 0 {
		t.Fatalf("a mesh that uploads manually sent %+v", cloud.sent)
	}

	counts, err := tx.DoTx(ctx, local, nil, func(ctx context.Context) ([]trace.TraceUploadCount, error) {
		return QueueUploads(ctx, local, []string{"conversation_1"})
	})
	if err != nil {
		t.Fatal(err)
	}
	// The trace, the request and its status, two hops, two messages and a
	// model trace.
	if len(counts) != 1 || counts[0].ConversationID != "conversation_1" || counts[0].Rows != 8 {
		t.Errorf("QueueUploads() = %+v, want 8 rows of conversation_1", counts)
	}
	uploader.uploadReady(ctx)
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), readTrace(t, ctx, cloudDB, "conversation_1"))

	counts, err = tx.DoTx(ctx, local, nil, func(ctx context.Context) ([]trace.TraceUploadCount, error) {
		return QueueUploads(ctx, local, []string{"conversation_1"})
	})
	if err != nil || len(counts) != 0 {
		t.Errorf("queuing a conversation again queued %+v (%v), want nothing", counts, err)
	}
	if _, err := tx.DoTx(ctx, local, nil, func(ctx context.Context) ([]trace.TraceUploadCount, error) {
		return QueueUploads(ctx, local, []string{"conversation_3"})
	}); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("queuing a conversation with no trace = %v, want sql.ErrNoRows", err)
	}
}

// An upload that fails is tried again after a second, then after twice as
// long each time, and other traces carry on in the meantime.
func TestUploaderTriesAFailedUploadAgainLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		local, notifier := openTraceDB(t)
		cloud := &cloudSender{answered: map[string]*UploadResult{}, fail: true}
		snapshot := testSnapshot()
		ctx = WithProvider(ctx, NewDBProvider(local, true))
		uploader := NewUploader(local, notifier, cloud)

		inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", snapshot) })
		start := time.Now()
		for _, wait := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} {
			retryAt := uploader.uploadReady(ctx)
			if got := retryAt.Sub(time.Now()); got != wait {
				t.Fatalf("after %d failures the upload waits %s, want %s", len(cloud.sent), got, wait)
			}
			sent := len(cloud.sent)
			uploader.uploadReady(ctx)
			if len(cloud.sent) != sent {
				t.Fatal("the upload was tried again before its wait ended")
			}
			time.Sleep(time.Until(retryAt))
		}
		if waited := time.Since(start); waited != 7*time.Second {
			t.Errorf("waited %s, want 7s", waited)
		}
	})
}

// An upload that refers to a row by index must refer to an earlier row of the
// right kind.
func TestApplyUploadRefusesABadReference(t *testing.T) {
	ctx := t.Context()
	cloudDB, _ := openTraceDB(t)
	snapshot := testSnapshot()
	local, _ := openTraceDB(t)
	inTx(t, ctx, local, func(ctx context.Context) {
		Start(WithProvider(ctx, NewDBProvider(local, false)), "conversation_1", snapshot)
	})
	stored := readTrace(t, ctx, local, "conversation_1")
	var config []byte
	var hash string
	inTx(t, ctx, local, func(ctx context.Context) {
		row, err := trace.NewTraceSnapshotQueries(local).GetByID(ctx, stored.trace.SnapshotID)
		if err != nil {
			t.Fatal(err)
		}
		config, hash = row.MeshConfig, row.Hash
	})

	zero := 0
	upload := &Upload{
		UploadKey:      "key",
		ConversationID: "conversation_1",
		Trace:          &UploadTrace{CreatedAt: time.Now(), SnapshotHash: hash, Snapshot: config},
		Rows: []UploadRow{
			{Request: &UploadRequest{CreatedAt: time.Now(), ConversationRequestID: "request_1"}},
			{Message: &UploadMessage{CreatedAt: time.Now(), Hop: UploadRef[trace.TraceHop]{Row: &zero}, Role: "USER", Parts: []byte(`{}`)}},
		},
	}
	_, err := tx.DoTx(ctx, cloudDB, nil, func(ctx context.Context) (struct{}, error) {
		_, _, err := ApplyUpload(ctx, cloudDB, upload)
		return struct{}{}, err
	})
	if !errors.Is(err, ErrInvalidUpload) {
		t.Errorf("ApplyUpload() = %v, want ErrInvalidUpload for a message on a request", err)
	}

	upload.Trace.Snapshot = []byte(`{"ID":"not an id"}`)
	_, err = tx.DoTx(ctx, cloudDB, nil, func(ctx context.Context) (struct{}, error) {
		_, _, err := ApplyUpload(ctx, cloudDB, upload)
		return struct{}{}, err
	})
	if !errors.Is(err, ErrInvalidUpload) {
		t.Errorf("ApplyUpload() = %v, want ErrInvalidUpload for a snapshot that doesn't match its hash", err)
	}
}

// An upload may refer to a row the cloud stored from an earlier upload only
// if the row is in the upload's trace.
func TestApplyUploadRefusesAReferenceToAnotherTrace(t *testing.T) {
	ctx := t.Context()
	cloudDB, _ := openTraceDB(t)
	config, err := json.Marshal(testSnapshot())
	if err != nil {
		t.Fatal(err)
	}
	start := &UploadTrace{CreatedAt: time.Now(), SnapshotHash: fmt.Sprintf("%x", sha256.Sum256(config)), Snapshot: config}

	first, err := applyUploadInTx(ctx, cloudDB, &Upload{
		UploadKey: "key_1", ConversationID: "conversation_1", Trace: start,
		Rows: []UploadRow{{Request: &UploadRequest{CreatedAt: time.Now(), ConversationRequestID: "request_1"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	requestRef := UploadRef[trace.TraceRequest]{ID: trace.EncodedTraceRequestID(first.IDs[0])}
	second, err := applyUploadInTx(ctx, cloudDB, &Upload{
		UploadKey: "key_2", ConversationID: "conversation_1",
		Rows: []UploadRow{{Hop: &UploadHop{CreatedAt: time.Now(), Request: requestRef, LinkID: "start", ActionID: "request"}}},
	})
	if err != nil {
		t.Fatalf("a hop on a request of its own trace: %v", err)
	}
	hopRef := UploadRef[trace.TraceHop]{ID: trace.EncodedTraceHopID(second.IDs[0])}

	_, err = applyUploadInTx(ctx, cloudDB, &Upload{
		UploadKey: "key_3", ConversationID: "conversation_2", Trace: start,
		Rows: []UploadRow{{Hop: &UploadHop{CreatedAt: time.Now(), Request: requestRef, LinkID: "start", ActionID: "request"}}},
	})
	if !errors.Is(err, ErrInvalidUpload) {
		t.Errorf("a hop on a request of another trace: %v, want ErrInvalidUpload", err)
	}
	_, err = applyUploadInTx(ctx, cloudDB, &Upload{
		UploadKey: "key_4", ConversationID: "conversation_2", Trace: start,
		Rows: []UploadRow{{Message: &UploadMessage{CreatedAt: time.Now(), Hop: hopRef, Role: "USER", Parts: []byte(`{}`)}}},
	})
	if !errors.Is(err, ErrInvalidUpload) {
		t.Errorf("a message on a hop of another trace: %v, want ErrInvalidUpload", err)
	}
}

func applyUploadInTx(ctx context.Context, db *tx.DB, upload *Upload) (*UploadResult, error) {
	return tx.DoTx(ctx, db, nil, func(ctx context.Context) (*UploadResult, error) {
		_, result, err := ApplyUpload(ctx, db, upload)
		return result, err
	})
}

// A running uploader sends the rows of each step when the step commits them.
func TestUploaderRunsWhenRowsAreQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		local, notifier := openTraceDB(t)
		cloudDB, _ := openTraceDB(t)
		cloud := &cloudSender{db: cloudDB, answered: map[string]*UploadResult{}}
		snapshot := testSnapshot()
		ctx = WithProvider(ctx, NewDBProvider(local, true))
		done := make(chan struct{})
		go func() {
			defer close(done)
			NewUploader(local, notifier, cloud).Run(ctx)
		}()
		synctest.Wait()

		inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", snapshot) })
		recordRequest(t, ctx, local, "conversation_1", "request_1")
		synctest.Wait()
		checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), readTrace(t, ctx, cloudDB, "conversation_1"))

		recordRequest(t, ctx, local, "conversation_1", "request_2")
		synctest.Wait()
		checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), readTrace(t, ctx, cloudDB, "conversation_1"))

		cancel()
		<-done
	})
}

// A model trace the cloud would refuse is left out, and the rest of the trace
// is sent.
func TestUploaderLeavesOutAModelTraceTheCloudWouldRefuse(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloudDB, _ := openTraceDB(t)
	cloud := &cloudSender{db: cloudDB, answered: map[string]*UploadResult{}}
	snapshot := testSnapshot()
	ctx = WithProvider(ctx, NewDBProvider(local, true))
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) {
		Start(ctx, "conversation_1", snapshot)
		AddRequest(ctx, "conversation_1", "request_1", "start", serializable.VString("hello"))
		ctx = AddHop(ctx, "start", "request_1", "link_1", "action_1")
		ctx = AgentStart(ctx)
		total := .25
		// A complete cost with no source or components.
		SetModelUsage(ctx, model.ModelUsage{Cost: &model.CostBreakdown{Version: 1, Currency: "USD", Status: model.CostComplete, TotalUSD: &total}})
		AgentEnd(ctx, nil)
	})
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() {
		t.Fatal("the upload failed")
	}
	stored := readTrace(t, ctx, cloudDB, "conversation_1")
	if len(stored.messages) != 2 || len(stored.models) != 0 {
		t.Errorf("the cloud has %d messages and %d model traces, want 2 and none", len(stored.messages), len(stored.models))
	}
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() || len(cloud.sent) != 2 {
		t.Errorf("the model trace left out was sent later: %d uploads", len(cloud.sent))
	}
}
