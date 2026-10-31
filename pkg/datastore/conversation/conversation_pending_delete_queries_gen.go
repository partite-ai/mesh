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
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type ConversationPendingDeleteQueries struct {
	*generatedConversationPendingDeleteQueries
}

func NewConversationPendingDeleteQueries(db modelg.DB) ConversationPendingDeleteQueries {
	return ConversationPendingDeleteQueries{&generatedConversationPendingDeleteQueries{db}}
}

type generatedConversationPendingDeleteQueries struct {
	db modelg.DB
}

func (q *generatedConversationPendingDeleteQueries) getDb() modelg.DB {
	return q.db
}

var _ conversationPendingDeleteQueries = (*generatedConversationPendingDeleteQueries)(nil)

func (q *generatedConversationPendingDeleteQueries) ClaimConversationPendingDeletes(ctx context.Context, retryAfter time.Time, maxAttempts int, limit int) ([]*ConversationPendingDelete, error) {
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

	sqlText__ += "SELECT id, conversation_id, enqueued_at, last_attempt_at, attempts, last_error "
	sqlText__ += "FROM conversation_pending_delete "
	sqlText__ += "WHERE (last_attempt_at IS NULL OR last_attempt_at < "
	sqlText__ += vars__.CreatePlaceholder("retry_after", retryAfter)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND attempts < "
	sqlText__ += vars__.CreatePlaceholder("max_attempts", maxAttempts)
	sqlText__ += " "
	sqlText__ += "ORDER BY id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationPendingDelete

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

		var result__ ConversationPendingDelete

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.OptionalScanner(&result__.LastAttemptAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.LastError, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "conversation_id":
				targets__[i__] = &result__.ConversationID

			case "enqueued_at":
				targets__[i__] = &result__.EnqueuedAt

			case "last_attempt_at":
				targets__[i__] = cvt__3

			case "attempts":
				targets__[i__] = &result__.Attempts

			case "last_error":
				targets__[i__] = cvt__5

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

func (q *generatedConversationPendingDeleteQueries) DeleteConversationPendingDelete(ctx context.Context, id ConversationPendingDeleteID) error {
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

	sqlText__ += "DELETE FROM conversation_pending_delete WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedConversationPendingDeleteQueries) EnqueueConversationPendingDelete(ctx context.Context, conversationID string) error {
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

	sqlText__ += "INSERT INTO conversation_pending_delete ( "
	sqlText__ += "conversation_id, "
	sqlText__ += "enqueued_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", conversationID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedConversationPendingDeleteQueries) MarkConversationPendingDeleteFailed(ctx context.Context, id ConversationPendingDeleteID, lastError string) error {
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

	sqlText__ += "UPDATE conversation_pending_delete "
	sqlText__ += "SET attempts = attempts + 1, "
	sqlText__ += "last_attempt_at = NOW(), "
	sqlText__ += "last_error = "
	sqlText__ += vars__.CreatePlaceholder("last_error", lastError)
	sqlText__ += " "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
