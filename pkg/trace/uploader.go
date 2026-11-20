package trace

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// An UploadSender sends uploads to the cloud.
type UploadSender interface {
	SendUpload(ctx context.Context, upload *Upload) (*UploadResult, error)
}

const (
	// maxUploadBytes is about how large an upload grows before the rest of a
	// trace's rows wait for the next. A row larger than it is sent alone.
	maxUploadBytes = 32 << 20

	// maxUploadRows is the most rows an upload has.
	maxUploadRows = 1000

	// An upload that fails is tried again after uploadRetryMin, then after
	// twice as long each time, up to uploadRetryMax.
	uploadRetryMin = time.Second
	uploadRetryMax = 5 * time.Minute
)

// An Uploader sends the trace rows queued on a mesh with cloud config to the
// cloud, one upload at a time.
type Uploader struct {
	db       *tx.DB
	notifier changenotifier.ChangeNotifier
	sender   UploadSender

	traceQueries    trace.TraceQueries
	snapshotQueries trace.TraceSnapshotQueries
	requestQueries  trace.TraceRequestQueries
	hopQueries      trace.TraceHopQueries
	messageQueries  trace.TraceMessageQueries
	modelQueries    trace.TraceModelQueries
	uploadQueries   trace.TraceUploadEntryQueries

	// retries are the traces whose last upload failed. Only Run uses them.
	retries map[trace.TraceID]*uploadRetry
}

type uploadRetry struct {
	failures int
	at       time.Time
}

func NewUploader(db *tx.DB, notifier changenotifier.ChangeNotifier, sender UploadSender) *Uploader {
	return &Uploader{
		db:              db,
		notifier:        notifier,
		sender:          sender,
		traceQueries:    trace.NewTraceQueries(db),
		snapshotQueries: trace.NewTraceSnapshotQueries(db),
		requestQueries:  trace.NewTraceRequestQueries(db),
		hopQueries:      trace.NewTraceHopQueries(db),
		messageQueries:  trace.NewTraceMessageQueries(db),
		modelQueries:    trace.NewTraceModelQueries(db),
		uploadQueries:   trace.NewTraceUploadEntryQueries(db),
		retries:         map[trace.TraceID]*uploadRetry{},
	}
}

// QueueUploads queues, in the transaction of ctx, the rows of the traces of
// conversationIDs that aren't queued, or of every trace when it is empty. It
// queues each trace's rows after the rows they refer to. It returns how many
// rows it queued, and the conversations named that have no trace.
func QueueUploads(ctx context.Context, db *tx.DB, conversationIDs []string) (int64, []string, error) {
	traceQueries := trace.NewTraceQueries(db)
	uploadQueries := trace.NewTraceUploadEntryQueries(db)

	var traceIDs []optional.Optional[trace.TraceID]
	if len(conversationIDs) == 0 {
		traceIDs = append(traceIDs, optional.Nil[trace.TraceID]())
	}
	var untraced []string
	for _, conversationID := range conversationIDs {
		traceRow, err := traceQueries.FindTraceByConversationID(ctx, conversationID)
		if errors.Is(err, sql.ErrNoRows) {
			untraced = append(untraced, conversationID)
			continue
		}
		if err != nil {
			return 0, nil, fmt.Errorf("the trace of conversation %s: %w", conversationID, err)
		}
		traceIDs = append(traceIDs, optional.Of(traceRow.ID))
	}

	var queued int64
	for _, traceID := range traceIDs {
		for _, queue := range []func(context.Context, optional.Optional[trace.TraceID]) (sql.Result, error){
			uploadQueries.QueueUnqueuedTraces,
			uploadQueries.QueueUnqueuedRequests,
			uploadQueries.QueueUnqueuedHops,
			uploadQueries.QueueUnqueuedMessages,
			uploadQueries.QueueUnqueuedModels,
			uploadQueries.QueueUnqueuedRequestStatuses,
		} {
			result, err := queue(ctx, traceID)
			if err != nil {
				return 0, nil, err
			}
			rows, err := result.RowsAffected()
			if err != nil {
				return 0, nil, err
			}
			queued += rows
		}
	}
	return queued, untraced, nil
}

// Run sends what is queued until ctx is done. It waits for more to be queued
// when nothing is left to send.
func (u *Uploader) Run(ctx context.Context) {
	watcher := u.notifier.Watch(changenotifier.EventTypeInsert, "trace_upload_entry")
	defer watcher.Close()
	for ctx.Err() == nil {
		retryAt := u.uploadReady(ctx)
		waitCtx, cancel := context.WithCancel(ctx)
		if !retryAt.IsZero() {
			waitCtx, cancel = context.WithDeadline(ctx, retryAt)
		}
		err := watcher.Wait(waitCtx)
		cancel()
		if errors.Is(err, changenotifier.ErrWatcherClosed) {
			return
		}
	}
}

// uploadReady sends an upload of each trace with rows to send that isn't
// waiting to try again, and goes on until none has rows left. It returns when
// the first of the traces waiting can try again, or the zero time when none
// is waiting.
func (u *Uploader) uploadReady(ctx context.Context) time.Time {
	for ctx.Err() == nil {
		traceIDs, err := tx.DoTx(ctx, u.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]trace.TraceID, error) {
			return u.uploadQueries.FindTracesToUpload(ctx)
		})
		if err != nil {
			log.Error(ctx, "trace upload: failed to list the traces to send", "error", err)
			return time.Now().Add(uploadRetryMin)
		}

		waiting := map[trace.TraceID]*uploadRetry{}
		var retryAt time.Time
		sent := false
		for _, traceID := range traceIDs {
			if retry, ok := u.retries[traceID]; ok && time.Now().Before(retry.at) {
				waiting[traceID] = retry
				if retryAt.IsZero() || retry.at.Before(retryAt) {
					retryAt = retry.at
				}
				continue
			}
			if err := u.uploadTrace(ctx, traceID); err != nil {
				if ctx.Err() != nil {
					return time.Time{}
				}
				retry := u.retries[traceID]
				if retry == nil {
					retry = &uploadRetry{}
				}
				retry.failures++
				retry.at = time.Now().Add(min(uploadRetryMin<<min(retry.failures-1, 20), uploadRetryMax))
				log.Warn(ctx, "trace upload failed", "trace", traceID.ExternalRepresentation(), "failures", retry.failures, "error", err)
				waiting[traceID] = retry
				if retryAt.IsZero() || retry.at.Before(retryAt) {
					retryAt = retry.at
				}
				continue
			}
			sent = true
		}
		u.retries = waiting
		if !sent {
			return retryAt
		}
	}
	return time.Time{}
}

// A builtUpload is an upload and what the uploader keeps to finish it.
// entries are the entries of its rows, in the same order. snapshot is the
// JSON of the trace's snapshot, for an upload that starts the trace. resend is
// whether the upload was built and keyed before; a new one is given its key
// up to lastSeq.
type builtUpload struct {
	upload   *Upload
	entries  []*trace.TraceUploadEntry
	snapshot json.RawMessage
	resend   bool
	lastSeq  int64
}

// uploadTrace sends an upload of the trace's rows. It does nothing if the
// trace has none to send.
func (u *Uploader) uploadTrace(ctx context.Context, traceID trace.TraceID) error {
	// The rows are read and encoded without the mesh's write lock, which is
	// taken only to give them the upload's key.
	built, err := tx.DoTx(ctx, u.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*builtUpload, error) {
		return u.buildUpload(ctx, traceID)
	})
	if err != nil || built == nil {
		return err
	}
	if !built.resend {
		_, err := tx.DoTx(ctx, u.db, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, u.uploadQueries.SetUploadKey(ctx, traceID, built.upload.UploadKey, built.lastSeq)
		})
		if err != nil {
			return err
		}
	}
	if len(built.upload.Rows) == 0 && built.upload.Trace == nil {
		// Every row was left out, so nothing is sent.
		_, err := tx.DoTx(ctx, u.db, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, u.uploadQueries.MarkUploadSent(ctx, traceID, built.upload.UploadKey, time.Now())
		})
		return err
	}

	result, err := u.sender.SendUpload(ctx, built.upload)
	if errors.Is(err, ErrSnapshotMissing) && built.upload.Trace != nil {
		built.upload.Trace.Snapshot = built.snapshot
		result, err = u.sender.SendUpload(ctx, built.upload)
	}
	if errors.Is(err, ErrTraceGone) {
		// The cloud deleted the trace. It stays deleted, and so does this
		// copy of it: later requests in the conversation aren't traced.
		_, err := tx.DoTx(ctx, u.db, nil, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, u.traceQueries.DeleteTrace(ctx, traceID)
		})
		return err
	}
	var rowErr *UploadRowError
	var refused *trace.TraceUploadEntry
	switch {
	case errors.As(err, &rowErr) && errors.Is(err, ErrInvalidUpload) && rowErr.Row >= 0 && rowErr.Row < len(built.entries):
		refused = built.entries[rowErr.Row]
	case errors.Is(err, ErrUploadTooLarge) && len(built.entries) == 1:
		refused = built.entries[0]
	}
	if refused != nil {
		// The cloud refuses the row every time it is sent, so it is left out
		// and the rest of the trace is sent without it.
		log.Warn(ctx, "trace upload: the cloud refused a row, leaving it out", "trace", traceID.ExternalRepresentation(), "kind", refused.Kind, "row", refused.RowID, "error", err)
		_, err := tx.DoTx(ctx, u.db, nil, func(ctx context.Context) (struct{}, error) {
			if err := u.uploadQueries.ClearUploadKey(ctx, traceID, built.upload.UploadKey); err != nil {
				return struct{}{}, err
			}
			return struct{}{}, u.uploadQueries.MarkEntryLeftOut(ctx, refused.Seq, time.Now())
		})
		return err
	}
	if err != nil {
		return err
	}
	if len(result.IDs) != len(built.upload.Rows) {
		return fmt.Errorf("the cloud answered %d IDs for %d rows", len(result.IDs), len(built.upload.Rows))
	}

	_, err = tx.DoTx(ctx, u.db, nil, func(ctx context.Context) (struct{}, error) {
		for i, entry := range built.entries {
			switch entry.Kind {
			case trace.TraceUploadKindRequest, trace.TraceUploadKindHop, trace.TraceUploadKindMessage:
				if result.IDs[i] == "" {
					return struct{}{}, fmt.Errorf("the cloud answered no ID for row %d, a %s", i, entry.Kind)
				}
				if err := u.uploadQueries.SetCloudID(ctx, entry.Seq, result.IDs[i]); err != nil {
					return struct{}{}, err
				}
			}
		}
		return struct{}{}, u.uploadQueries.MarkUploadSent(ctx, traceID, built.upload.UploadKey, time.Now())
	})
	return err
}

// buildUpload builds an upload of the trace's oldest unsent rows. If an
// upload of them was built before and not sent, it builds that one again, with
// the same rows and key. Otherwise it gives the upload a new key, which the
// rows are given after it is built.
func (u *Uploader) buildUpload(ctx context.Context, traceID trace.TraceID) (*builtUpload, error) {
	entries, err := u.uploadQueries.FindUnsentEntries(ctx, traceID, maxUploadRows)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	traceRow, err := u.traceQueries.FindTraceByID(ctx, traceID)
	if err != nil {
		return nil, err
	}

	built := &builtUpload{upload: &Upload{ConversationID: traceRow.ConversationID, Rows: []UploadRow{}}, resend: entries[0].UploadKey.HasValue()}
	if built.resend {
		built.upload.UploadKey = entries[0].UploadKey.Value()
	} else {
		key := make([]byte, 16)
		rand.Read(key)
		built.upload.UploadKey = hex.EncodeToString(key)
	}

	rows := &builtRows{indexes: map[uploadRowKey]int{}, leftOut: map[uploadRowKey]bool{}}
	size := 0
	for _, entry := range entries {
		if built.resend && entry.UploadKey.Value() != built.upload.UploadKey {
			break
		}
		if entry.Kind == trace.TraceUploadKindTrace {
			snapshot, err := u.snapshotQueries.GetByID(ctx, traceRow.SnapshotID)
			if err != nil {
				return nil, err
			}
			built.upload.Trace = &UploadTrace{CreatedAt: traceRow.CreatedAt, SnapshotHash: snapshot.Hash}
			built.snapshot = snapshot.MeshConfig
			built.lastSeq = entry.Seq
			continue
		}

		key := uploadRowKey{entry.Kind, entry.RowID}
		row, err := u.readUploadRow(ctx, entry, rows)
		if errors.Is(err, errRowLeftOut) {
			log.Warn(ctx, "trace upload: leaving out a row that refers to a row that can't be sent", "trace", traceID.ExternalRepresentation(), "kind", entry.Kind, "row", entry.RowID)
			row, err = nil, nil
		}
		if err != nil {
			return nil, err
		}
		if row == nil {
			rows.leftOut[key] = true
			built.lastSeq = entry.Seq
			continue
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		if !built.resend && len(built.entries) > 0 && size+len(encoded) > maxUploadBytes {
			break
		}
		size += len(encoded)
		rows.indexes[key] = len(built.upload.Rows)
		built.upload.Rows = append(built.upload.Rows, *row)
		built.entries = append(built.entries, entry)
		built.lastSeq = entry.Seq
	}
	return built, nil
}

type uploadRowKey struct {
	kind  trace.TraceUploadKind
	rowID int64
}

// builtRows are the rows of an upload being built: the index of each row in
// the upload, and the rows left out of it.
type builtRows struct {
	indexes map[uploadRowKey]int
	leftOut map[uploadRowKey]bool
}

// errRowLeftOut is the error of a row that refers to a row that can't be
// sent: one left out of its upload, refused by the cloud, or never queued.
var errRowLeftOut = errors.New("the row it refers to can't be sent")

// buildRef builds the reference to a row of kind, a T: to it by index if it
// is in the upload, or else by the ID the cloud gave it when it was sent.
func buildRef[T any](ctx context.Context, u *Uploader, kind trace.TraceUploadKind, rowID int64, rows *builtRows) (UploadRef[T], error) {
	key := uploadRowKey{kind, rowID}
	if index, ok := rows.indexes[key]; ok {
		return UploadRef[T]{Row: &index}, nil
	}
	if rows.leftOut[key] {
		return UploadRef[T]{}, errRowLeftOut
	}
	sent, err := u.uploadQueries.FindEntry(ctx, kind, rowID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Queuing the row failed when it was recorded.
		return UploadRef[T]{}, errRowLeftOut
	case err != nil:
		return UploadRef[T]{}, err
	case sent.CloudID.HasValue():
		return UploadRef[T]{ID: common.EncodedID[T](sent.CloudID.Value())}, nil
	case sent.SentAt.HasValue():
		// The row was left out of its upload, or the cloud refused it.
		return UploadRef[T]{}, errRowLeftOut
	}
	return UploadRef[T]{}, fmt.Errorf("%s %d hasn't been sent", kind, rowID)
}

// readUploadRow reads the row of entry as an upload row. rows are the rows
// already in the upload, or left out of it. It returns no row for a model trace the cloud
// would refuse, which is left out so the rest of the trace can be sent.
func (u *Uploader) readUploadRow(ctx context.Context, entry *trace.TraceUploadEntry, rows *builtRows) (*UploadRow, error) {
	switch entry.Kind {
	case trace.TraceUploadKindRequest:
		request, err := u.requestQueries.FindByID(ctx, trace.TraceRequestID(entry.RowID))
		if err != nil {
			return nil, err
		}
		return &UploadRow{Request: &UploadRequest{
			CreatedAt:             request.CreatedAt,
			ConversationRequestID: string(request.ConversationRequestID),
		}}, nil

	case trace.TraceUploadKindRequestStatus:
		request, err := u.requestQueries.FindByID(ctx, trace.TraceRequestID(entry.RowID))
		if err != nil {
			return nil, err
		}
		requestRef, err := buildRef[trace.TraceRequest](ctx, u, trace.TraceUploadKindRequest, entry.RowID, rows)
		if err != nil {
			return nil, err
		}
		status := &UploadRequestStatus{Request: requestRef, Status: string(request.Status.Value())}
		if request.StatusData != nil {
			statusData, err := serializable.AppendValueJSON(nil, request.StatusData)
			if err != nil {
				return nil, err
			}
			status.StatusData = statusData
		}
		return &UploadRow{RequestStatus: status}, nil

	case trace.TraceUploadKindHop:
		hop, err := u.hopQueries.FindByID(ctx, trace.TraceHopID(entry.RowID))
		if err != nil {
			return nil, err
		}
		requestRef, err := buildRef[trace.TraceRequest](ctx, u, trace.TraceUploadKindRequest, int64(hop.TraceRequestID), rows)
		if err != nil {
			return nil, err
		}
		uploaded := &UploadHop{CreatedAt: hop.CreatedAt, Request: requestRef, LinkID: hop.LinkID, ActionID: hop.ActionID}
		if hop.ParentID.HasValue() {
			parentRef, err := buildRef[trace.TraceHop](ctx, u, trace.TraceUploadKindHop, int64(hop.ParentID.Value()), rows)
			if err != nil {
				return nil, err
			}
			uploaded.Parent = &parentRef
		}
		return &UploadRow{Hop: uploaded}, nil

	case trace.TraceUploadKindMessage:
		message, err := u.messageQueries.FindByID(ctx, trace.TraceMessageID(entry.RowID))
		if err != nil {
			return nil, err
		}
		hopRef, err := buildRef[trace.TraceHop](ctx, u, trace.TraceUploadKindHop, int64(message.HopID), rows)
		if err != nil {
			return nil, err
		}
		parts, err := serializable.AppendValueJSON(nil, message.MessageParts)
		if err != nil {
			return nil, err
		}
		return &UploadRow{Message: &UploadMessage{
			CreatedAt:    message.CreatedAt,
			Hop:          hopRef,
			Role:         string(message.MessageRole),
			Parts:        parts,
			IsError:      message.IsError,
			ErrorMessage: message.ErrorMessage,
		}}, nil

	case trace.TraceUploadKindModel:
		model, err := u.modelQueries.FindByID(ctx, trace.TraceModelID(entry.RowID))
		if err != nil {
			return nil, err
		}
		record := &ModelTraceRecord{
			TokensIn: model.TokensIn, TokensOut: model.TokensOut, TokensTotal: model.TokensTotal,
			TokensUncachedIn: model.TokensUncachedIn, TokensCacheRead: model.TokensCacheRead,
			TokensCacheWrite: model.TokensCacheWrite, TokensReasoning: model.TokensReasoning,
			CostTotal: model.CostTotal, Metadata: model.Metadata, CostBreakdown: model.CostBreakdown,
		}
		if err := ValidateModelTraceRecord(record); err != nil {
			log.Warn(ctx, "trace upload: leaving out a model trace the cloud would refuse", "model_trace", model.ID.ExternalRepresentation(), "error", err)
			return nil, nil
		}
		messageRef, err := buildRef[trace.TraceMessage](ctx, u, trace.TraceUploadKindMessage, int64(model.TraceMessageID), rows)
		if err != nil {
			return nil, err
		}
		return &UploadRow{Model: &UploadModel{
			CreatedAt: model.CreatedAt, Message: messageRef, ProviderType: model.ProviderType.Key(),
			TimeStart: model.TimeStart, TimeEnd: model.TimeEnd,
			TokensIn: model.TokensIn, TokensOut: model.TokensOut, TokensTotal: model.TokensTotal,
			TokensUncachedIn: model.TokensUncachedIn, TokensCacheRead: model.TokensCacheRead,
			TokensCacheWrite: model.TokensCacheWrite, TokensReasoning: model.TokensReasoning,
			CostTotal: model.CostTotal, ModelName: model.ModelName,
			Config: model.Config, Usage: model.Usage, Metadata: model.Metadata, CostBreakdown: model.CostBreakdown,
		}}, nil
	}
	return nil, fmt.Errorf("an upload entry of unknown kind %q", entry.Kind)
}
