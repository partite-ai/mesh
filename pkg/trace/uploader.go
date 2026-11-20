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

// An UploadSender sends uploads to the cloud. When the cloud answers that the
// trace is gone, that it doesn't have the snapshot, or that the upload is
// invalid, the error is ErrTraceGone, ErrSnapshotMissing or ErrInvalidUpload.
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
// rows it queued for each conversation. A conversation without a trace is
// sql.ErrNoRows.
func QueueUploads(ctx context.Context, db *tx.DB, conversationIDs []string) ([]trace.TraceUploadCount, error) {
	traceQueries := trace.NewTraceQueries(db)
	uploadQueries := trace.NewTraceUploadEntryQueries(db)

	var traceIDs []optional.Optional[trace.TraceID]
	if len(conversationIDs) == 0 {
		traceIDs = append(traceIDs, optional.Nil[trace.TraceID]())
	}
	for _, conversationID := range conversationIDs {
		traceRow, err := traceQueries.FindTraceByConversationID(ctx, conversationID)
		if err != nil {
			return nil, fmt.Errorf("the trace of conversation %s: %w", conversationID, err)
		}
		traceIDs = append(traceIDs, optional.Of(traceRow.ID))
	}

	lastSeq, err := uploadQueries.FindLastSeq(ctx)
	if err != nil {
		return nil, err
	}
	for _, traceID := range traceIDs {
		for _, queue := range []func(context.Context, optional.Optional[trace.TraceID]) error{
			uploadQueries.QueueUnqueuedTraces,
			uploadQueries.QueueUnqueuedRequests,
			uploadQueries.QueueUnqueuedHops,
			uploadQueries.QueueUnqueuedMessages,
			uploadQueries.QueueUnqueuedModels,
			uploadQueries.QueueUnqueuedRequestStatuses,
		} {
			if err := queue(ctx, traceID); err != nil {
				return nil, err
			}
		}
	}
	return uploadQueries.CountQueuedAfter(ctx, lastSeq)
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
// JSON of the trace's snapshot, for an upload that starts the trace.
type builtUpload struct {
	upload   *Upload
	entries  []*trace.TraceUploadEntry
	snapshot json.RawMessage
}

// uploadTrace sends an upload of the trace's rows. It does nothing if the
// trace has none to send.
func (u *Uploader) uploadTrace(ctx context.Context, traceID trace.TraceID) error {
	built, err := tx.DoTx(ctx, u.db, nil, func(ctx context.Context) (*builtUpload, error) {
		return u.buildUpload(ctx, traceID)
	})
	if err != nil || built == nil {
		return err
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
// the same rows and key. Otherwise it gives the rows a new key.
func (u *Uploader) buildUpload(ctx context.Context, traceID trace.TraceID) (*builtUpload, error) {
	entries, err := u.uploadQueries.FindUnsentEntries(ctx, traceID, maxUploadRows)
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	traceRow, err := u.traceQueries.FindTraceByID(ctx, traceID)
	if err != nil {
		return nil, err
	}

	resend := entries[0].UploadKey.HasValue()
	built := &builtUpload{upload: &Upload{ConversationID: traceRow.ConversationID, Rows: []UploadRow{}}}
	if resend {
		built.upload.UploadKey = entries[0].UploadKey.Value()
	} else {
		key := make([]byte, 16)
		rand.Read(key)
		built.upload.UploadKey = hex.EncodeToString(key)
	}

	rowIndexes := map[uploadRowKey]int{}
	size := 0
	var lastSeq int64
	for _, entry := range entries {
		if resend && entry.UploadKey.Value() != built.upload.UploadKey {
			break
		}
		if entry.Kind == trace.TraceUploadKindTrace {
			snapshot, err := u.snapshotQueries.GetByID(ctx, traceRow.SnapshotID)
			if err != nil {
				return nil, err
			}
			built.upload.Trace = &UploadTrace{CreatedAt: traceRow.CreatedAt, SnapshotHash: snapshot.Hash}
			built.snapshot = snapshot.MeshConfig
			lastSeq = entry.Seq
			continue
		}

		row, err := u.readUploadRow(ctx, entry, rowIndexes)
		if err != nil {
			return nil, err
		}
		if row == nil {
			lastSeq = entry.Seq
			continue
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		if !resend && len(built.entries) > 0 && size+len(encoded) > maxUploadBytes {
			break
		}
		size += len(encoded)
		rowIndexes[uploadRowKey{entry.Kind, entry.RowID}] = len(built.upload.Rows)
		built.upload.Rows = append(built.upload.Rows, *row)
		built.entries = append(built.entries, entry)
		lastSeq = entry.Seq
	}

	if !resend {
		if err := u.uploadQueries.SetUploadKey(ctx, traceID, built.upload.UploadKey, lastSeq); err != nil {
			return nil, err
		}
	}
	return built, nil
}

type uploadRowKey struct {
	kind  trace.TraceUploadKind
	rowID int64
}

// buildRef builds the reference to a row of kind, a T: to it by index if it
// is in the upload, in rowIndexes, or else by the ID the cloud gave it when
// it was sent.
func buildRef[T any](ctx context.Context, u *Uploader, kind trace.TraceUploadKind, rowID int64, rowIndexes map[uploadRowKey]int) (UploadRef[T], error) {
	if index, ok := rowIndexes[uploadRowKey{kind, rowID}]; ok {
		return UploadRef[T]{Row: &index}, nil
	}
	sent, err := u.uploadQueries.FindEntry(ctx, kind, rowID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !sent.CloudID.HasValue() {
		return UploadRef[T]{}, fmt.Errorf("%s %d hasn't been sent", kind, rowID)
	}
	if err != nil {
		return UploadRef[T]{}, err
	}
	return UploadRef[T]{ID: common.EncodedID[T](sent.CloudID.Value())}, nil
}

// readUploadRow reads the row of entry as an upload row. rowIndexes are the
// rows already in the upload. It returns no row for a model trace the cloud
// would refuse, which is left out so the rest of the trace can be sent.
func (u *Uploader) readUploadRow(ctx context.Context, entry *trace.TraceUploadEntry, rowIndexes map[uploadRowKey]int) (*UploadRow, error) {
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
		requestRef, err := buildRef[trace.TraceRequest](ctx, u, trace.TraceUploadKindRequest, entry.RowID, rowIndexes)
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
		requestRef, err := buildRef[trace.TraceRequest](ctx, u, trace.TraceUploadKindRequest, int64(hop.TraceRequestID), rowIndexes)
		if err != nil {
			return nil, err
		}
		uploaded := &UploadHop{CreatedAt: hop.CreatedAt, Request: requestRef, LinkID: hop.LinkID, ActionID: hop.ActionID}
		if hop.ParentID.HasValue() {
			parentRef, err := buildRef[trace.TraceHop](ctx, u, trace.TraceUploadKindHop, int64(hop.ParentID.Value()), rowIndexes)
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
		hopRef, err := buildRef[trace.TraceHop](ctx, u, trace.TraceUploadKindHop, int64(message.HopID), rowIndexes)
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
		messageRef, err := buildRef[trace.TraceMessage](ctx, u, trace.TraceUploadKindMessage, int64(model.TraceMessageID), rowIndexes)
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
