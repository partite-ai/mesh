package rest

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/optional"
)

const (
	defaultEventFetchLimit = 100
	maxEventFetchLimit     = 1000
	// catchUpBatchSize pages the stream catch-up reads so no single
	// read-only transaction loads an unbounded backlog.
	catchUpBatchSize = 1000
)

// NotificationChannelAPI serves notification channel event streams. Unlike
// ConversationAPI it does not wrap handlers in a stream-long transaction:
// stream reads run in a short read-only transaction per catch-up cycle, and
// change notifications are wake-ups only, never data.
type NotificationChannelAPI struct {
	db             *tx.DB
	channelQueries convdb.NotificationChannelQueries
	queueQueries   convdb.NotificationChannelQueueQueries
	changeNotifier changenotifier.ChangeNotifier
	router         http.Handler
}

func NewNotificationChannelAPI(db *tx.DB, changeNotifier changenotifier.ChangeNotifier) *NotificationChannelAPI {
	mux := http.NewServeMux()
	a := &NotificationChannelAPI{
		db:             db,
		channelQueries: convdb.NewNotificationChannelQueries(db),
		queueQueries:   convdb.NewNotificationChannelQueueQueries(db),
		changeNotifier: changeNotifier,
		router:         mux,
	}
	mux.Handle("PUT /notification-channels/{notification_channel_id}", plainHandler(a.handlePutChannel))
	mux.Handle("GET /notification-channels/{notification_channel_id}/events", plainHandler(a.handleGetEvents))
	return a
}

func (a *NotificationChannelAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.router.ServeHTTP(w, r)
}

func plainHandler(f func(*http.Request) response) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f(r).WriteResponse(w)
	}
}

func (a *NotificationChannelAPI) handlePutChannel(r *http.Request) response {
	channelID, respErr := notificationChannelIDParam(r)
	if respErr != nil {
		return respErr
	}
	rows, err := tx.DoTx(r.Context(), a.db, nil, func(ctx context.Context) (int64, error) {
		res, err := a.channelQueries.CreateNotificationChannelIfAbsent(ctx, channelID)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	})
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error creating notification channel", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error creating notification channel"),
		}
	}
	data := map[string]any{"id": channelID}
	if rows == 1 {
		return createdResponse{location: r.URL.Path, data: data}
	}
	return &jsonResponse{data: data}
}

func (a *NotificationChannelAPI) handleGetEvents(r *http.Request) response {
	channelExternalID, respErr := notificationChannelIDParam(r)
	if respErr != nil {
		return respErr
	}
	nChannel, respErr := a.resolveNotificationChannel(r, channelExternalID)
	if respErr != nil {
		return respErr
	}
	after, respErr := lastChannelEventID(r)
	if respErr != nil {
		return respErr
	}

	ct, ok := negotiateMediaType(r, []string{"text/event-stream", "application/jsonl", "application/x-ndjson", "application/json"})
	if !ok {
		log.LogAttrs(r.Context(), slog.LevelInfo, "no acceptable media type", slog.String("accept", r.Header.Get("Accept")))
		return varyAcceptResponse{notAcceptableResponse{}}
	}
	switch ct {
	case "text/event-stream":
		return varyAcceptResponse{a.streamEvents(r, nChannel.ID, after, false, ct)}
	case "application/jsonl", "application/x-ndjson":
		return varyAcceptResponse{a.streamEvents(r, nChannel.ID, after, true, ct)}
	default:
		return varyAcceptResponse{a.fetchEvents(r, nChannel.ID, after)}
	}
}

// fetchEvents serves the application/json single-fetch mode.
func (a *NotificationChannelAPI) fetchEvents(r *http.Request, nChannelID convdb.NotificationChannelID, after int64) response {
	limit := defaultEventFetchLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxEventFetchLimit {
			log.LogAttrs(r.Context(), slog.LevelInfo, "invalid limit", slog.String("limit", raw))
			return &parameterErrorResponse{"limit", fmt.Sprintf("limit must be an integer from 1 to %d", maxEventFetchLimit)}
		}
		limit = parsed
	}

	outputs, err := tx.DoTx(r.Context(), a.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.NotificationChannelOutput, error) {
		return a.queueQueries.FindNotificationChannelOutputs(ctx, nChannelID, after, limit)
	})
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelError, "error reading notification channel", slog.Any("error", err))
		return &errorResponse{
			err: errors.Enhanced(err).WithUserMessage("error reading notification channel"),
		}
	}

	next := after
	eventList := make([]map[string]any, 0, len(outputs))
	for _, o := range outputs {
		eventList = append(eventList, notificationChannelOutputJSON(o))
		next = o.NotificationChannelOffset
	}
	return &jsonResponse{data: map[string]any{
		"events": eventList,
		"next":   eventIDToken(next),
	}}
}

// streamEvents serves the SSE and JSONL modes: catch up from the cursor, then block on the change notifier and re-read.
func (a *NotificationChannelAPI) streamEvents(r *http.Request, nChannelID convdb.NotificationChannelID, after int64, jsonLines bool, ct string) response {

	return funcResponse(func(w http.ResponseWriter) {
		rc := http.NewResponseController(w)
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusOK)

		var ew streamEventWriter
		if jsonLines {
			ew = newJSONLEventWriter(r.Context(), w, rc)
		} else {
			ew = newSSEEventWriter(r.Context(), w, rc)
		}
		defer ew.Close()

		// Watch before the first read so an insert between the read and
		// the wait cannot be missed.
		watcher := a.changeNotifier.Watch(changenotifier.EventTypeInsert, "notification_channel_queue",
			changenotifier.IntEq("notification_channel_id", int64(nChannelID)))
		defer watcher.Close()

		for {
			for {
				outputs, err := tx.DoTx(r.Context(), a.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*convdb.NotificationChannelOutput, error) {
					return a.queueQueries.FindNotificationChannelOutputs(ctx, nChannelID, after, catchUpBatchSize)
				})
				if err != nil {
					log.LogAttrs(r.Context(), slog.LevelError, "error reading notification channel", slog.Any("error", err))
					ew.WriteError("error reading stream")
					return
				}
				for _, o := range outputs {
					if err := ew.WriteEvent(eventIDToken(o.NotificationChannelOffset), "message", notificationChannelOutputJSON(o)); err != nil {
						// Debug because this is likely a client disconnect.
						log.LogAttrs(r.Context(), slog.LevelDebug, "error writing event", slog.Any("error", err))
						return
					}
					after = o.NotificationChannelOffset
				}
				ew.Flush()
				if len(outputs) < catchUpBatchSize {
					break
				}
			}

			if err := watcher.Wait(r.Context()); err != nil {
				return
			}
		}
	})
}

func (a *NotificationChannelAPI) resolveNotificationChannel(r *http.Request, externalID string) (*convdb.NotificationChannel, response) {
	ch, err := tx.DoTx(r.Context(), a.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*convdb.NotificationChannel, error) {
		return a.channelQueries.GetNotificationChannelByExternalID(ctx, externalID)
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.LogAttrs(r.Context(), slog.LevelInfo, "notification channel not found", slog.String("notification_channel_id", externalID))
			return nil, notFoundResponse{"notification channel not found"}
		}
		log.LogAttrs(r.Context(), slog.LevelError, "error reading notification channel", slog.Any("error", err))
		return nil, &errorResponse{err: errors.Enhanced(err).WithUserMessage("error reading notification channel")}
	}
	return ch, nil
}

// notificationChannelOutputJSON wraps one request output in the channel
// envelope: the event id and routing ids around the output, which is
// serialized exactly as the per-request events endpoint serializes it. Its
// type, "notification", tells it apart from a server_error in a stream.
func notificationChannelOutputJSON(o *convdb.NotificationChannelOutput) map[string]any {
	var inReplyTo optional.Optional[conversation.RequestOutputID]
	if o.InReplyTo.HasValue() {
		inReplyTo = optional.Of(conversation.RequestOutputID(o.InReplyTo.Value()))
	}
	m := map[string]any{
		"type":            "notification",
		"id":              eventIDToken(o.NotificationChannelOffset),
		"conversation_id": o.ConversationID.ExternalRepresentation(),
		"request_id":      o.RequestID.ExternalRepresentation(),
		"event": requestOutputJSON(conversation.RequestOutput{
			ID:         conversation.RequestOutputID(o.OutputID),
			OutputType: o.ItemType,
			Data:       o.Data,
			InReplyTo:  inReplyTo,
		}),
	}
	if o.ConversationExternalID.HasValue() {
		m["conversation_external_id"] = o.ConversationExternalID.Value()
	}
	return m
}

// eventIDToken encodes a channel offset as the external event id.
func eventIDToken(offset int64) string {
	return convdb.NotificationChannelOutputID(offset).ExternalRepresentation()
}

func lastChannelEventID(r *http.Request) (int64, response) {
	lastEventID := r.Header.Get("Last-Event-ID")
	if lastEventID == "" {
		return 0, nil
	}
	offset, err := common.ParseID[convdb.NotificationChannelOutput](lastEventID)
	if err != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "error parsing Last-Event-ID", slog.Any("error", err))
		return 0, &parameterErrorResponse{"Last-Event-ID", "error parsing Last-Event-ID"}
	}
	return int64(offset), nil
}

// notificationChannelIDParam validates the channel path segment with the
// same rules as the Partite-Notification-Channel header value.
func notificationChannelIDParam(r *http.Request) (string, response) {
	channelID := r.PathValue("notification_channel_id")
	if len(channelID) == 0 || len(channelID) > maxNotificationChannelBytes {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid notification_channel_id", slog.Int("bytes", len(channelID)))
		return "", &parameterErrorResponse{"notification_channel_id", fmt.Sprintf("must be 1 to %d bytes", maxNotificationChannelBytes)}
	}
	if !utf8.ValidString(channelID) {
		log.LogAttrs(r.Context(), slog.LevelInfo, "notification_channel_id is not valid UTF-8")
		return "", &parameterErrorResponse{"notification_channel_id", "must be valid UTF-8"}
	}
	return channelID, nil
}
