// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type NotificationChannelQueueQueries struct {
	*generatedNotificationChannelQueueQueries
}

func NewNotificationChannelQueueQueries(db modelg.DB) NotificationChannelQueueQueries {
	return NotificationChannelQueueQueries{&generatedNotificationChannelQueueQueries{db}}
}

type generatedNotificationChannelQueueQueries struct {
	db modelg.DB
}

func (q *generatedNotificationChannelQueueQueries) getDb() modelg.DB {
	return q.db
}

var _ notificationChannelQueueQueries = (*generatedNotificationChannelQueueQueries)(nil)

func (q *generatedNotificationChannelQueueQueries) CreateNotificationChannelQueueEntry(ctx context.Context, notificationChannelID NotificationChannelID, notificationChannelOffset int64, requestOutputID ConversationRequestOutputID) error {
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

	sqlText__ += "INSERT INTO notification_channel_queue ( "
	sqlText__ += "notification_channel_id, "
	sqlText__ += "notification_channel_offset, "
	sqlText__ += "request_output_id "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("notification_channel_id", converters.EntityIDValuer(notificationChannelID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("notification_channel_offset", notificationChannelOffset)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("request_output_id", converters.EntityIDValuer(requestOutputID))
	sqlText__ += " "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedNotificationChannelQueueQueries) FindNotificationChannelOutputs(ctx context.Context, notificationChannelID NotificationChannelID, afterOffset int64, limit int) ([]*NotificationChannelOutput, error) {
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

	sqlText__ += "SELECT "
	sqlText__ += "q.notification_channel_offset AS notification_channel_offset, "
	sqlText__ += "o.id AS output_id, "
	sqlText__ += "o.item_type AS item_type, "
	sqlText__ += "o.data AS data, "
	sqlText__ += "o.in_reply_to AS in_reply_to, "
	sqlText__ += "r.conversation_id AS conversation_id, "
	sqlText__ += "c.external_id AS conversation_external_id, "
	sqlText__ += "o.request_id AS request_id "
	sqlText__ += "FROM notification_channel_queue q "
	sqlText__ += "JOIN conversation_request_output o ON o.id = q.request_output_id "
	sqlText__ += "JOIN conversation_request r ON r.id = o.request_id "
	sqlText__ += "JOIN conversation c ON c.id = r.conversation_id "
	sqlText__ += "WHERE q.notification_channel_id = "
	sqlText__ += vars__.CreatePlaceholder("notification_channel_id", converters.EntityIDValuer(notificationChannelID))
	sqlText__ += " "
	sqlText__ += "AND q.notification_channel_offset > "
	sqlText__ += vars__.CreatePlaceholder("after_offset", afterOffset)
	sqlText__ += " "
	sqlText__ += "ORDER BY q.notification_channel_offset ASC "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*NotificationChannelOutput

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

		var result__ NotificationChannelOutput

		cvt__1 := converters.EntityIDScanner(&result__.OutputID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.SerializableValueScanner(&result__.Data)

		cvt__4 := converters.OptionalScanner(&result__.InReplyTo, func(dst__ *ConversationRequestOutputID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__5 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.ConversationExternalID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.EntityIDScanner(&result__.RequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "notification_channel_offset":
				targets__[i__] = &result__.NotificationChannelOffset

			case "output_id":
				targets__[i__] = cvt__1

			case "item_type":
				targets__[i__] = &result__.ItemType

			case "data":
				targets__[i__] = cvt__3

			case "in_reply_to":
				targets__[i__] = cvt__4

			case "conversation_id":
				targets__[i__] = cvt__5

			case "conversation_external_id":
				targets__[i__] = cvt__6

			case "request_id":
				targets__[i__] = cvt__7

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
