package trace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/common"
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

// fakeCloud takes uploads as the cloud does. It keeps the rows of each
// conversation's trace, gives requests, hops and messages IDs, and answers an
// upload sent again with what it answered the first time.
type fakeCloud struct {
	sent      []Upload
	answered  map[string]*UploadResult
	snapshots map[string]bool
	traces    map[string]*cloudTrace
	lastID    int64
	// loseResponse takes the next upload and then fails, as if its response
	// were lost.
	loseResponse bool
	// fail fails each upload without taking it.
	fail bool
	// refuse, when set, answers each upload it returns an error for with
	// that error, without taking it.
	refuse func(upload *Upload) error
}

func newFakeCloud() *fakeCloud {
	return &fakeCloud{answered: map[string]*UploadResult{}, snapshots: map[string]bool{}, traces: map[string]*cloudTrace{}}
}

// cloudTrace is a trace as the cloud received it. A row refers to the row it
// belongs to by that row's index.
type cloudTrace struct {
	createdAt  time.Time
	requests   []*cloudRequest
	hops       []*cloudHop
	messages   []*cloudMessage
	models     []*cloudModel
	requestIDs map[trace.EncodedTraceRequestID]int
	hopIDs     map[trace.EncodedTraceHopID]int
	messageIDs map[trace.EncodedTraceMessageID]int
}

type cloudRequest struct {
	*UploadRequest
	status *UploadRequestStatus
}

type cloudHop struct {
	*UploadHop
	request int
	// parent is -1 for a root hop.
	parent int
}

type cloudMessage struct {
	*UploadMessage
	hop int
}

type cloudModel struct {
	*UploadModel
	message int
}

func (c *fakeCloud) SendUpload(ctx context.Context, upload *Upload) (*UploadResult, error) {
	sent := *upload
	if upload.Trace != nil {
		uploadedTrace := *upload.Trace
		sent.Trace = &uploadedTrace
	}
	c.sent = append(c.sent, sent)
	if c.fail {
		return nil, errors.New("the cloud is down")
	}
	if c.refuse != nil {
		if err := c.refuse(upload); err != nil {
			return nil, err
		}
	}
	if result, ok := c.answered[upload.UploadKey]; ok {
		return result, nil
	}
	result, err := c.takeUpload(upload)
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

// takeUpload keeps the rows of upload. On a row that refers to a row the
// trace doesn't have, it fails, and keeps the rows before it.
func (c *fakeCloud) takeUpload(upload *Upload) (*UploadResult, error) {
	stored, ok := c.traces[upload.ConversationID]
	if !ok {
		if upload.Trace == nil {
			return nil, ErrTraceGone
		}
		if !c.snapshots[upload.Trace.SnapshotHash] {
			if len(upload.Trace.Snapshot) == 0 {
				return nil, ErrSnapshotMissing
			}
			c.snapshots[upload.Trace.SnapshotHash] = true
		}
		stored = &cloudTrace{
			createdAt:  upload.Trace.CreatedAt,
			requestIDs: map[trace.EncodedTraceRequestID]int{},
			hopIDs:     map[trace.EncodedTraceHopID]int{},
			messageIDs: map[trace.EncodedTraceMessageID]int{},
		}
		c.traces[upload.ConversationID] = stored
	}

	result := &UploadResult{IDs: make([]string, len(upload.Rows))}
	// The index of each request, hop and message of the upload in the trace's
	// rows of its kind, by its row in the upload.
	requestRows, hopRows, messageRows := map[int]int{}, map[int]int{}, map[int]int{}
	for i, row := range upload.Rows {
		switch {
		case row.Request != nil:
			c.lastID++
			id := trace.TraceRequestID(c.lastID).Encode()
			requestRows[i], stored.requestIDs[id] = len(stored.requests), len(stored.requests)
			stored.requests = append(stored.requests, &cloudRequest{UploadRequest: row.Request})
			result.IDs[i] = string(id)

		case row.RequestStatus != nil:
			request, err := findCloudRow(row.RequestStatus.Request, stored.requestIDs, requestRows)
			if err != nil {
				return nil, err
			}
			stored.requests[request].status = row.RequestStatus

		case row.Hop != nil:
			request, err := findCloudRow(row.Hop.Request, stored.requestIDs, requestRows)
			if err != nil {
				return nil, err
			}
			parent := -1
			if row.Hop.Parent != nil {
				if parent, err = findCloudRow(*row.Hop.Parent, stored.hopIDs, hopRows); err != nil {
					return nil, err
				}
			}
			c.lastID++
			id := trace.TraceHopID(c.lastID).Encode()
			hopRows[i], stored.hopIDs[id] = len(stored.hops), len(stored.hops)
			stored.hops = append(stored.hops, &cloudHop{UploadHop: row.Hop, request: request, parent: parent})
			result.IDs[i] = string(id)

		case row.Message != nil:
			hop, err := findCloudRow(row.Message.Hop, stored.hopIDs, hopRows)
			if err != nil {
				return nil, err
			}
			c.lastID++
			id := trace.TraceMessageID(c.lastID).Encode()
			messageRows[i], stored.messageIDs[id] = len(stored.messages), len(stored.messages)
			stored.messages = append(stored.messages, &cloudMessage{UploadMessage: row.Message, hop: hop})
			result.IDs[i] = string(id)

		case row.Model != nil:
			message, err := findCloudRow(row.Model.Message, stored.messageIDs, messageRows)
			if err != nil {
				return nil, err
			}
			stored.models = append(stored.models, &cloudModel{UploadModel: row.Model, message: message})
		}
	}
	return result, nil
}

// findCloudRow returns the index, in the trace's rows of its kind, of the row
// ref refers to: by the ID the cloud gave it, or by its row in the upload.
func findCloudRow[T any](ref UploadRef[T], ids map[common.EncodedID[T]]int, uploadRows map[int]int) (int, error) {
	index, ok := ids[ref.ID]
	if ref.Row != nil {
		index, ok = uploadRows[*ref.Row]
	}
	if !ok {
		return 0, fmt.Errorf("the cloud has no row %+v", ref)
	}
	return index, nil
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
func checkSameTrace(t *testing.T, local *storedTrace, cloud *cloudTrace) {
	t.Helper()
	if cloud == nil {
		t.Fatal("the cloud has no trace")
	}
	if !cloud.createdAt.Equal(local.trace.CreatedAt) {
		t.Errorf("the trace was created at %s in the cloud, %s on the mesh", cloud.createdAt, local.trace.CreatedAt)
	}
	if len(cloud.requests) != len(local.requests) || len(cloud.hops) != len(local.hops) ||
		len(cloud.messages) != len(local.messages) || len(cloud.models) != len(local.models) {
		t.Fatalf("the cloud has %d requests, %d hops, %d messages and %d models; the mesh %d, %d, %d and %d",
			len(cloud.requests), len(cloud.hops), len(cloud.messages), len(cloud.models),
			len(local.requests), len(local.hops), len(local.messages), len(local.models))
	}
	requestIndex := map[trace.TraceRequestID]int{}
	for i, request := range local.requests {
		requestIndex[request.ID] = i
	}
	hopIndex := map[trace.TraceHopID]int{}
	for i, hop := range local.hops {
		hopIndex[hop.ID] = i
	}
	messageIndex := map[trace.TraceMessageID]int{}
	for i, message := range local.messages {
		messageIndex[message.ID] = i
	}

	for i, request := range local.requests {
		got := cloud.requests[i]
		var status, statusData string
		if got.status != nil {
			status, statusData = got.status.Status, string(got.status.StatusData)
		}
		if got.ConversationRequestID != string(request.ConversationRequestID) || !got.CreatedAt.Equal(request.CreatedAt) ||
			status != string(request.Status.Value()) || statusData != encodeValue(t, request.StatusData) {
			t.Errorf("request %d is %+v, %s %s, in the cloud; %+v on the mesh", i, got.UploadRequest, status, statusData, request)
		}
	}
	for i, hop := range local.hops {
		got := cloud.hops[i]
		parent := -1
		if hop.ParentID.HasValue() {
			parent = hopIndex[hop.ParentID.Value()]
		}
		if got.LinkID != hop.LinkID || got.ActionID != hop.ActionID || !got.CreatedAt.Equal(hop.CreatedAt) ||
			got.request != requestIndex[hop.TraceRequestID] || got.parent != parent {
			t.Errorf("hop %d is %+v in the cloud, %+v on the mesh", i, got, hop)
		}
	}
	for i, message := range local.messages {
		got := cloud.messages[i]
		if got.Role != string(message.MessageRole) || got.IsError != message.IsError || got.ErrorMessage != message.ErrorMessage ||
			!got.CreatedAt.Equal(message.CreatedAt) || string(got.Parts) != encodeValue(t, message.MessageParts) ||
			got.hop != hopIndex[message.HopID] {
			t.Errorf("message %d is %+v in the cloud, %+v on the mesh", i, got, message)
		}
	}
	for i, m := range local.models {
		got := cloud.models[i]
		if got.ProviderType != m.ProviderType.Key() || got.ModelName != m.ModelName || !got.CreatedAt.Equal(m.CreatedAt) ||
			!got.TimeStart.Equal(m.TimeStart) || !got.TimeEnd.Equal(m.TimeEnd) ||
			got.TokensIn != m.TokensIn || got.TokensOut != m.TokensOut || got.TokensTotal != m.TokensTotal ||
			got.TokensUncachedIn != m.TokensUncachedIn || got.TokensCacheRead != m.TokensCacheRead ||
			got.TokensCacheWrite != m.TokensCacheWrite || got.TokensReasoning != m.TokensReasoning || got.CostTotal != m.CostTotal ||
			string(got.Config.Value()) != string(m.Config.Value()) || string(got.Usage.Value()) != string(m.Usage.Value()) ||
			string(got.Metadata.Value()) != string(m.Metadata.Value()) || string(got.CostBreakdown.Value()) != string(m.CostBreakdown.Value()) ||
			got.message != messageIndex[m.TraceMessageID] {
			t.Errorf("model trace %d is %+v in the cloud, %+v on the mesh", i, got, m)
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
	cloud := newFakeCloud()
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
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), cloud.traces["conversation_1"])

	recordRequest(t, ctx, local, "conversation_1", "request_2")
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() {
		t.Fatalf("an upload failed: %+v", cloud.sent)
	}
	if last := cloud.sent[len(cloud.sent)-1]; last.Trace != nil {
		t.Errorf("a later upload started the trace again: %+v", last)
	}
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), cloud.traces["conversation_1"])

	// A second conversation on the same mesh version names the snapshot the
	// cloud now has, and doesn't send it.
	sentBefore := len(cloud.sent)
	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_2", snapshot) })
	recordRequest(t, ctx, local, "conversation_2", "request_3")
	uploader.uploadReady(ctx)
	if len(cloud.sent) != sentBefore+1 || len(cloud.sent[sentBefore].Trace.Snapshot) != 0 {
		t.Errorf("the second conversation's upload was %+v", cloud.sent[sentBefore:])
	}
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_2"), cloud.traces["conversation_2"])
}

// When the response to an upload is lost, the upload is sent again with the
// same rows and key, so the cloud doesn't write the rows twice, even though
// more rows were recorded in between.
func TestUploaderResendsAnUploadWhoseResponseWasLost(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloud := newFakeCloud()
	cloud.loseResponse = true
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
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), cloud.traces["conversation_1"])
}

// A trace the cloud deleted stays deleted: the mesh deletes its copy, and
// later requests in the conversation aren't traced.
func TestUploaderDeletesATraceTheCloudDeleted(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloud := newFakeCloud()
	snapshot := testSnapshot()
	ctx = WithProvider(ctx, NewDBProvider(local, true))
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", snapshot) })
	recordRequest(t, ctx, local, "conversation_1", "request_1")
	uploader.uploadReady(ctx)
	delete(cloud.traces, "conversation_1")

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
	if _, ok := cloud.traces["conversation_1"]; ok {
		t.Error("the cloud has the trace it deleted again")
	}
}

// A mesh that uploads manually queues nothing as it records. Queuing a
// conversation queues its rows, parents first, and then they are sent.
func TestQueueUploadsQueuesWhatWasRecorded(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloud := newFakeCloud()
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

	queued, err := tx.DoTx(ctx, local, nil, func(ctx context.Context) (int64, error) {
		queued, _, err := QueueUploads(ctx, local, []string{"conversation_1"})
		return queued, err
	})
	if err != nil {
		t.Fatal(err)
	}
	// The trace, the request and its status, two hops, two messages and a
	// model trace.
	if queued != 8 {
		t.Errorf("QueueUploads() queued %d rows, want 8", queued)
	}
	uploader.uploadReady(ctx)
	checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), cloud.traces["conversation_1"])

	queued, err = tx.DoTx(ctx, local, nil, func(ctx context.Context) (int64, error) {
		queued, _, err := QueueUploads(ctx, local, []string{"conversation_1"})
		return queued, err
	})
	if err != nil || queued != 0 {
		t.Errorf("queuing a conversation again queued %d rows (%v), want none", queued, err)
	}
	untraced, err := tx.DoTx(ctx, local, nil, func(ctx context.Context) ([]string, error) {
		_, untraced, err := QueueUploads(ctx, local, []string{"conversation_3", "conversation_2"})
		return untraced, err
	})
	if err != nil || len(untraced) != 1 || untraced[0] != "conversation_3" {
		t.Errorf("queuing a conversation with no trace and one with = %v (%v), want conversation_3 without a trace", untraced, err)
	}
}

// An upload that fails is tried again after a second, then after twice as
// long each time, and other traces carry on in the meantime.
func TestUploaderTriesAFailedUploadAgainLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		local, notifier := openTraceDB(t)
		cloud := &fakeCloud{fail: true}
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

// A row the cloud refuses is left out, with the rows that refer to it, and the
// rest of the trace is sent without them.
func TestUploaderLeavesOutARowTheCloudRefuses(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloud := newFakeCloud()
	cloud.refuse = func(upload *Upload) error {
		for i, row := range upload.Rows {
			if row.Message != nil && row.Message.Role == string(trace.AgentRole) {
				return &UploadRowError{Row: i, Err: fmt.Errorf("%w: the parts can't be read", ErrInvalidUpload)}
			}
		}
		return nil
	}
	ctx = WithProvider(ctx, NewDBProvider(local, true))
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", testSnapshot()) })
	recordRequest(t, ctx, local, "conversation_1", "request_1")
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() {
		t.Fatalf("the uploader is waiting to try again: %+v", cloud.sent)
	}
	sent := cloud.traces["conversation_1"]
	if len(sent.requests) != 1 || sent.requests[0].status == nil || len(sent.hops) != 2 || len(sent.messages) != 1 || len(sent.models) != 0 {
		t.Errorf("the cloud has %d requests, %d hops, %d messages and %d model traces, want 1, 2, 1 and 0",
			len(sent.requests), len(sent.hops), len(sent.messages), len(sent.models))
	}
	checkNothingUnsent(t, ctx, local)
}

// A row too large for the cloud, sent alone, is left out.
func TestUploaderLeavesOutARowTooLargeForTheCloud(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloud := newFakeCloud()
	provider := newDBProvider(local, true)
	ctx = WithProvider(ctx, provider)
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", testSnapshot()) })
	recordRequest(t, ctx, local, "conversation_1", "request_1")
	uploader.uploadReady(ctx)
	hopID := readTrace(t, ctx, local, "conversation_1").hops[0].ID.Encode()
	inTx(t, ctx, local, func(ctx context.Context) {
		if _, err := provider.createTraceMessage(ctx, hopID, trace.UserRole, serializable.VString("a very long message"), false, optional.Nil[string]()); err != nil {
			t.Fatal(err)
		}
	})

	cloud.refuse = func(upload *Upload) error {
		if len(upload.Rows) == 1 {
			return ErrUploadTooLarge
		}
		return nil
	}
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() {
		t.Fatalf("the uploader is waiting to try again: %+v", cloud.sent)
	}
	if sent := cloud.traces["conversation_1"]; len(sent.messages) != 2 {
		t.Errorf("the cloud has %d messages, want the 2 sent before", len(sent.messages))
	}
	checkNothingUnsent(t, ctx, local)
}

// When queuing a row failed, the rows that refer to it can't be sent either,
// and are left out, and the rest of the trace is sent.
func TestUploaderLeavesOutRowsThatReferToARowNeverQueued(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloud := newFakeCloud()
	ctx = WithProvider(ctx, NewDBProvider(local, true))
	uploader := NewUploader(local, notifier, cloud)

	inTx(t, ctx, local, func(ctx context.Context) { Start(ctx, "conversation_1", testSnapshot()) })
	recordRequest(t, ctx, local, "conversation_1", "request_1")
	rootHop := readTrace(t, ctx, local, "conversation_1").hops[0]
	inTx(t, ctx, local, func(ctx context.Context) {
		if _, err := local.Exec(ctx, `DELETE FROM trace_upload_entry WHERE kind = 'hop' AND row_id = ?`, int64(rootHop.ID)); err != nil {
			t.Fatal(err)
		}
	})

	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() {
		t.Fatalf("the uploader is waiting to try again: %+v", cloud.sent)
	}
	sent := cloud.traces["conversation_1"]
	if len(sent.requests) != 1 || sent.requests[0].status == nil || len(sent.hops) != 0 || len(sent.messages) != 0 || len(sent.models) != 0 {
		t.Errorf("the cloud has %d requests, %d hops, %d messages and %d model traces, want the request with its status alone",
			len(sent.requests), len(sent.hops), len(sent.messages), len(sent.models))
	}
	checkNothingUnsent(t, ctx, local)
}

func checkNothingUnsent(t *testing.T, ctx context.Context, db *tx.DB) {
	t.Helper()
	traces, err := tx.DoTx(ctx, db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]trace.TraceID, error) {
		return trace.NewTraceUploadEntryQueries(db).FindTracesToUpload(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(traces) != 0 {
		t.Errorf("traces %v still have rows to send", traces)
	}
}

// A running uploader sends the rows of each step when the step commits them.
func TestUploaderRunsWhenRowsAreQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		local, notifier := openTraceDB(t)
		cloud := newFakeCloud()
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
		checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), cloud.traces["conversation_1"])

		recordRequest(t, ctx, local, "conversation_1", "request_2")
		synctest.Wait()
		checkSameTrace(t, readTrace(t, ctx, local, "conversation_1"), cloud.traces["conversation_1"])

		cancel()
		<-done
	})
}

// A model trace the cloud would refuse is left out, and the rest of the trace
// is sent.
func TestUploaderLeavesOutAModelTraceTheCloudWouldRefuse(t *testing.T) {
	ctx := t.Context()
	local, notifier := openTraceDB(t)
	cloud := newFakeCloud()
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
	stored := cloud.traces["conversation_1"]
	if len(stored.messages) != 2 || len(stored.models) != 0 {
		t.Errorf("the cloud has %d messages and %d model traces, want 2 and none", len(stored.messages), len(stored.models))
	}
	if retryAt := uploader.uploadReady(ctx); !retryAt.IsZero() || len(cloud.sent) != 2 {
		t.Errorf("the model trace left out was sent later: %d uploads", len(cloud.sent))
	}
}
