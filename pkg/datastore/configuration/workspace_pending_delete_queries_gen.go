// Generated source. DO NOT EDIT
package configuration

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

type WorkspacePendingDeleteQueries struct {
	*generatedWorkspacePendingDeleteQueries
}

func NewWorkspacePendingDeleteQueries(db modelg.DB) WorkspacePendingDeleteQueries {
	return WorkspacePendingDeleteQueries{&generatedWorkspacePendingDeleteQueries{db}}
}

type generatedWorkspacePendingDeleteQueries struct {
	db modelg.DB
}

func (q *generatedWorkspacePendingDeleteQueries) getDb() modelg.DB {
	return q.db
}

var _ workspacePendingDeleteQueries = (*generatedWorkspacePendingDeleteQueries)(nil)

func (q *generatedWorkspacePendingDeleteQueries) ClaimWorkspacePendingDeletes(ctx context.Context, retryAfter time.Time, limit int) ([]*WorkspacePendingDelete, error) {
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

	sqlText__ += "SELECT id, workspace_id, scope, enqueued_at, last_attempt_at, attempts, last_error "
	sqlText__ += "FROM workspace_pending_delete "
	sqlText__ += "WHERE last_attempt_at IS NULL OR last_attempt_at < "
	sqlText__ += vars__.CreatePlaceholder("retry_after", retryAfter)
	sqlText__ += " "
	sqlText__ += "ORDER BY id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*WorkspacePendingDelete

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

		var result__ WorkspacePendingDelete

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.WorkspaceID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.OptionalScanner(&result__.LastAttemptAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.LastError, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "workspace_id":
				targets__[i__] = cvt__1

			case "scope":
				targets__[i__] = &result__.Scope

			case "enqueued_at":
				targets__[i__] = &result__.EnqueuedAt

			case "last_attempt_at":
				targets__[i__] = cvt__4

			case "attempts":
				targets__[i__] = &result__.Attempts

			case "last_error":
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

func (q *generatedWorkspacePendingDeleteQueries) DeleteWorkspacePendingDelete(ctx context.Context, id WorkspacePendingDeleteID) error {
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

	sqlText__ += "DELETE FROM workspace_pending_delete WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedWorkspacePendingDeleteQueries) EnqueueWorkspacePendingDelete(ctx context.Context, workspaceID WorkspaceID, scope WorkspaceScope) error {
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

	sqlText__ += "INSERT INTO workspace_pending_delete ( "
	sqlText__ += "workspace_id, "
	sqlText__ += "scope, "
	sqlText__ += "enqueued_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("workspace_id", converters.EntityIDValuer(workspaceID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope", scope)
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

func (q *generatedWorkspacePendingDeleteQueries) MarkWorkspacePendingDeleteFailed(ctx context.Context, id WorkspacePendingDeleteID, lastError string) error {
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

	sqlText__ += "UPDATE workspace_pending_delete "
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
