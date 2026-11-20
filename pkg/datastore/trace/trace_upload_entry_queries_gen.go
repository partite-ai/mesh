// Generated source. DO NOT EDIT
package trace

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"strings"
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type TraceUploadEntryQueries struct {
	*generatedTraceUploadEntryQueries
}

func NewTraceUploadEntryQueries(db modelg.DB) TraceUploadEntryQueries {
	return TraceUploadEntryQueries{&generatedTraceUploadEntryQueries{db}}
}

type generatedTraceUploadEntryQueries struct {
	db modelg.DB
}

func (q *generatedTraceUploadEntryQueries) getDb() modelg.DB {
	return q.db
}

var _ traceUploadEntryQueries = (*generatedTraceUploadEntryQueries)(nil)

func (q *generatedTraceUploadEntryQueries) CountQueuedAfter(ctx context.Context, seq int64) ([]TraceUploadCount, error) {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "SELECT t.conversation_id, COUNT(*) AS rows "
	sqlText__ += "FROM trace_upload_entry e "
	sqlText__ += "JOIN trace t ON t.id = e.trace_id "
	sqlText__ += "WHERE e.seq > "
	sqlText__ += vars__.CreatePlaceholder("seq", seq)
	sqlText__ += " "
	sqlText__ += "GROUP BY t.conversation_id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []TraceUploadCount

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		cols__, err__ := row__.Columns()
		if err__ != nil {
			return nil, err__
		}
		if targets__ == nil {
			targets__ = make([]any, len(cols__))
		}

		var result__ TraceUploadCount

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "conversation_id":
				targets__[i__] = &result__.ConversationID

			case "rows":
				targets__[i__] = &result__.Rows

			default:
				if !strings.HasPrefix(colName__, "$$") {
					return nil, fmt.Errorf("unexpected column %s", colName__)
				}
				contextVarTarget__ := modelg.ContextVarsFromContext(ctx).GetScanTarget(colName__[2:])
				if contextVarTarget__ == nil {
					var dummy any
					contextVarTarget__ = &dummy
				}
				targets__[i__] = contextVarTarget__
			}
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, result__)

	}

	return allRows__, nil

}

func (q *generatedTraceUploadEntryQueries) FindEntry(ctx context.Context, kind TraceUploadKind, rowID int64) (*TraceUploadEntry, error) {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "SELECT * FROM trace_upload_entry WHERE kind = "
	sqlText__ += vars__.CreatePlaceholder("kind", kind)
	sqlText__ += " "
	sqlText__ += "AND row_id = "
	sqlText__ += vars__.CreatePlaceholder("row_id", rowID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceUploadEntry

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.UploadKey, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.SentAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.CloudID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return &result__, err__
		}

		if targets__ == nil {

			cols__, err__ := row__.Columns()
			if err__ != nil {
				return &result__, err__
			}

			targets__ = make([]any, len(cols__))
			for i__, colName__ := range cols__ {
				switch colName__ {

				case "seq":
					targets__[i__] = &result__.Seq

				case "trace_id":
					targets__[i__] = cvt__1

				case "kind":
					targets__[i__] = &result__.Kind

				case "row_id":
					targets__[i__] = &result__.RowID

				case "upload_key":
					targets__[i__] = cvt__4

				case "sent_at":
					targets__[i__] = cvt__5

				case "cloud_id":
					targets__[i__] = cvt__6

				default:
					if !strings.HasPrefix(colName__, "$$") {
						return &result__, fmt.Errorf("unexpected column %s", colName__)
					}
					contextVarTarget__ := modelg.ContextVarsFromContext(ctx).GetScanTarget(colName__[2:])
					if contextVarTarget__ == nil {
						var dummy any
						contextVarTarget__ = &dummy
					}
					targets__[i__] = contextVarTarget__
				}
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return &result__, err
		}
		return &result__, nil
	}

	return &result__, sql.ErrNoRows

}

func (q *generatedTraceUploadEntryQueries) FindLastSeq(ctx context.Context) (int64, error) {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "SELECT COALESCE(MAX(seq), 0) FROM trace_upload_entry; "

	var result__ int64

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return result__, err__
		}

		if targets__ == nil {

			targets__ = []any{

				&result__,
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return result__, err
		}
		return result__, nil
	}

	return result__, sql.ErrNoRows

}

func (q *generatedTraceUploadEntryQueries) FindTracesToUpload(ctx context.Context) ([]TraceID, error) {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "SELECT trace_id "
	sqlText__ += "FROM trace_upload_entry "
	sqlText__ += "WHERE sent_at IS NULL "
	sqlText__ += "GROUP BY trace_id "
	sqlText__ += "ORDER BY MIN(seq); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []TraceID

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		var result__ TraceID

		cvt__ := converters.EntityIDScanner(&result__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		targets__ = []any{

			cvt__,
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, result__)

	}

	return allRows__, nil

}

func (q *generatedTraceUploadEntryQueries) FindUnsentEntries(ctx context.Context, traceID TraceID, limit int) ([]*TraceUploadEntry, error) {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "SELECT * "
	sqlText__ += "FROM trace_upload_entry "
	sqlText__ += "WHERE trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "AND sent_at IS NULL "
	sqlText__ += "ORDER BY seq "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceUploadEntry

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		cols__, err__ := row__.Columns()
		if err__ != nil {
			return nil, err__
		}
		if targets__ == nil {
			targets__ = make([]any, len(cols__))
		}

		var result__ TraceUploadEntry

		cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.OptionalScanner(&result__.UploadKey, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.SentAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.CloudID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "seq":
				targets__[i__] = &result__.Seq

			case "trace_id":
				targets__[i__] = cvt__1

			case "kind":
				targets__[i__] = &result__.Kind

			case "row_id":
				targets__[i__] = &result__.RowID

			case "upload_key":
				targets__[i__] = cvt__4

			case "sent_at":
				targets__[i__] = cvt__5

			case "cloud_id":
				targets__[i__] = cvt__6

			default:
				if !strings.HasPrefix(colName__, "$$") {
					return nil, fmt.Errorf("unexpected column %s", colName__)
				}
				contextVarTarget__ := modelg.ContextVarsFromContext(ctx).GetScanTarget(colName__[2:])
				if contextVarTarget__ == nil {
					var dummy any
					contextVarTarget__ = &dummy
				}
				targets__[i__] = contextVarTarget__
			}
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, &result__)

	}

	return allRows__, nil

}

func (q *generatedTraceUploadEntryQueries) MarkUploadSent(ctx context.Context, traceID TraceID, uploadKey string, sentAt time.Time) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "UPDATE trace_upload_entry "
	sqlText__ += "SET sent_at = "
	sqlText__ += vars__.CreatePlaceholder("sent_at", sentAt)
	sqlText__ += " "
	sqlText__ += ", upload_key = NULL "
	sqlText__ += "WHERE trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "AND sent_at IS NULL AND upload_key = "
	sqlText__ += vars__.CreatePlaceholder("upload_key", uploadKey)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueHop(ctx context.Context, hopID TraceHopID) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT r.trace_id, 'hop' , h.id "
	sqlText__ += "FROM trace_hop h "
	sqlText__ += "JOIN trace_request r ON r.id = h.trace_request_id "
	sqlText__ += "WHERE h.id = "
	sqlText__ += vars__.CreatePlaceholder("hop_id", converters.EntityIDValuer(hopID))
	sqlText__ += " "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueMessage(ctx context.Context, messageID TraceMessageID) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT r.trace_id, 'message' , m.id "
	sqlText__ += "FROM trace_message m "
	sqlText__ += "JOIN trace_hop h ON h.id = m.hop_id "
	sqlText__ += "JOIN trace_request r ON r.id = h.trace_request_id "
	sqlText__ += "WHERE m.id = "
	sqlText__ += vars__.CreatePlaceholder("message_id", converters.EntityIDValuer(messageID))
	sqlText__ += " "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueModel(ctx context.Context, modelID TraceModelID) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT r.trace_id, 'model' , mt.id "
	sqlText__ += "FROM trace_model mt "
	sqlText__ += "JOIN trace_message m ON m.id = mt.trace_message_id "
	sqlText__ += "JOIN trace_hop h ON h.id = m.hop_id "
	sqlText__ += "JOIN trace_request r ON r.id = h.trace_request_id "
	sqlText__ += "WHERE mt.id = "
	sqlText__ += vars__.CreatePlaceholder("model_id", converters.EntityIDValuer(modelID))
	sqlText__ += " "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueRequest(ctx context.Context, requestID TraceRequestID) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT trace_id, 'request' , id FROM trace_request WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueRequestStatus(ctx context.Context, conversationRequestID conversation.RequestID) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT trace_id, 'request_status' , id FROM trace_request "
	sqlText__ += "WHERE conversation_request_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_request_id", conversationRequestID)
	sqlText__ += " "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueTrace(ctx context.Context, traceID TraceID) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += ", 'trace' , "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT DO NOTHING; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueUnqueuedHops(ctx context.Context, traceID optional.Optional[TraceID]) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT r.trace_id, 'hop' , h.id "
	sqlText__ += "FROM trace_hop h "
	sqlText__ += "JOIN trace_request r ON r.id = h.trace_request_id "
	sqlText__ += "WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'hop' AND e.row_id = h.id) "
	if traceID.HasValue() {
		sqlText__ += "AND r.trace_id = "
		sqlText__ += vars__.CreatePlaceholder("trace_id", converters.OptionalValuer(traceID, func(src__ TraceID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY h.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueUnqueuedMessages(ctx context.Context, traceID optional.Optional[TraceID]) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT r.trace_id, 'message' , m.id "
	sqlText__ += "FROM trace_message m "
	sqlText__ += "JOIN trace_hop h ON h.id = m.hop_id "
	sqlText__ += "JOIN trace_request r ON r.id = h.trace_request_id "
	sqlText__ += "WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'message' AND e.row_id = m.id) "
	if traceID.HasValue() {
		sqlText__ += "AND r.trace_id = "
		sqlText__ += vars__.CreatePlaceholder("trace_id", converters.OptionalValuer(traceID, func(src__ TraceID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY m.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueUnqueuedModels(ctx context.Context, traceID optional.Optional[TraceID]) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT r.trace_id, 'model' , mt.id "
	sqlText__ += "FROM trace_model mt "
	sqlText__ += "JOIN trace_message m ON m.id = mt.trace_message_id "
	sqlText__ += "JOIN trace_hop h ON h.id = m.hop_id "
	sqlText__ += "JOIN trace_request r ON r.id = h.trace_request_id "
	sqlText__ += "WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'model' AND e.row_id = mt.id) "
	if traceID.HasValue() {
		sqlText__ += "AND r.trace_id = "
		sqlText__ += vars__.CreatePlaceholder("trace_id", converters.OptionalValuer(traceID, func(src__ TraceID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY mt.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueUnqueuedRequestStatuses(ctx context.Context, traceID optional.Optional[TraceID]) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT r.trace_id, 'request_status' , r.id "
	sqlText__ += "FROM trace_request r "
	sqlText__ += "WHERE r.status IS NOT NULL AND r.status <> 'active' "
	sqlText__ += "AND NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'request_status' AND e.row_id = r.id) "
	if traceID.HasValue() {
		sqlText__ += "AND r.trace_id = "
		sqlText__ += vars__.CreatePlaceholder("trace_id", converters.OptionalValuer(traceID, func(src__ TraceID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY r.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueUnqueuedRequests(ctx context.Context, traceID optional.Optional[TraceID]) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT r.trace_id, 'request' , r.id "
	sqlText__ += "FROM trace_request r "
	sqlText__ += "WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'request' AND e.row_id = r.id) "
	if traceID.HasValue() {
		sqlText__ += "AND r.trace_id = "
		sqlText__ += vars__.CreatePlaceholder("trace_id", converters.OptionalValuer(traceID, func(src__ TraceID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY r.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) QueueUnqueuedTraces(ctx context.Context, traceID optional.Optional[TraceID]) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "INSERT INTO trace_upload_entry (trace_id, kind, row_id) "
	sqlText__ += "SELECT t.id, 'trace' , t.id "
	sqlText__ += "FROM trace t "
	sqlText__ += "WHERE NOT EXISTS (SELECT 1 FROM trace_upload_entry e WHERE e.kind = 'trace' AND e.row_id = t.id) "
	if traceID.HasValue() {
		sqlText__ += "AND t.id = "
		sqlText__ += vars__.CreatePlaceholder("trace_id", converters.OptionalValuer(traceID, func(src__ TraceID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY t.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) SetCloudID(ctx context.Context, seq int64, cloudID string) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "UPDATE trace_upload_entry SET cloud_id = "
	sqlText__ += vars__.CreatePlaceholder("cloud_id", cloudID)
	sqlText__ += " "
	sqlText__ += "WHERE seq = "
	sqlText__ += vars__.CreatePlaceholder("seq", seq)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTraceUploadEntryQueries) SetUploadKey(ctx context.Context, traceID TraceID, uploadKey string, lastSeq int64) error {
	var sqlText__ string
	vars__ := q.db.CreateVariablesScope()
	var queryBuildErrs__ []error
	collectErr__ := func(s string, err error) string {
		if err != nil {
			queryBuildErrs__ = append(queryBuildErrs__, err)
		}
		return s
	}
	_ = collectErr__

	sqlText__ += "UPDATE trace_upload_entry "
	sqlText__ += "SET upload_key = "
	sqlText__ += vars__.CreatePlaceholder("upload_key", uploadKey)
	sqlText__ += " "
	sqlText__ += "WHERE trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "AND sent_at IS NULL AND seq <= "
	sqlText__ += vars__.CreatePlaceholder("last_seq", lastSeq)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
