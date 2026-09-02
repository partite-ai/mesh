// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type CheckpointActionQueries struct {
	*generatedCheckpointActionQueries
}

func NewCheckpointActionQueries(db modelg.DB) CheckpointActionQueries {
	return CheckpointActionQueries{&generatedCheckpointActionQueries{db}}
}

type generatedCheckpointActionQueries struct {
	db modelg.DB
}

func (q *generatedCheckpointActionQueries) getDb() modelg.DB {
	return q.db
}

var _ checkpointActionQueries = (*generatedCheckpointActionQueries)(nil)

func (q *generatedCheckpointActionQueries) CreateCheckpointAction(ctx context.Context, params *CheckpointActionCreateParams) (*CheckpointAction, error) {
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

	sqlText__ += "INSERT INTO "
	sqlText__ += "checkpoint_action(checkpoint_id, action_id, status, action_type, target, input, results, is_error, created_at, updated_at) "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(params.CheckpointID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("action_id", params.ActionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("status", params.Status)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("action_type", params.ActionType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("target", converters.SerializableValueValuer(params.Target))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("input", converters.SerializableValueValuer(params.Input))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("results", converters.SerializableValueValuer(params.Results))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("is_error", params.IsError)
	sqlText__ += " "
	sqlText__ += ", NOW(), NOW()) "
	sqlText__ += "RETURNING *; "

	var result__ CheckpointAction

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.CheckpointID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.SerializableValueScanner(&result__.Target)

	cvt__6 := converters.SerializableValueScanner(&result__.Input)

	cvt__7 := converters.SerializableValueScanner(&result__.Results)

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

				case "id":
					targets__[i__] = cvt__0

				case "checkpoint_id":
					targets__[i__] = cvt__1

				case "action_id":
					targets__[i__] = &result__.ActionID

				case "status":
					targets__[i__] = &result__.Status

				case "action_type":
					targets__[i__] = &result__.ActionType

				case "target":
					targets__[i__] = cvt__5

				case "input":
					targets__[i__] = cvt__6

				case "results":
					targets__[i__] = cvt__7

				case "is_error":
					targets__[i__] = &result__.IsError

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedCheckpointActionQueries) FindCheckpointActionsByCheckpoint(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointAction, error) {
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
	sqlText__ += "* "
	sqlText__ += "FROM "
	sqlText__ += "checkpoint_action "
	sqlText__ += "WHERE "
	sqlText__ += "checkpoint_id = "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(checkpointID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*CheckpointAction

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

		var result__ CheckpointAction

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.CheckpointID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.SerializableValueScanner(&result__.Target)

		cvt__6 := converters.SerializableValueScanner(&result__.Input)

		cvt__7 := converters.SerializableValueScanner(&result__.Results)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "checkpoint_id":
				targets__[i__] = cvt__1

			case "action_id":
				targets__[i__] = &result__.ActionID

			case "status":
				targets__[i__] = &result__.Status

			case "action_type":
				targets__[i__] = &result__.ActionType

			case "target":
				targets__[i__] = cvt__5

			case "input":
				targets__[i__] = cvt__6

			case "results":
				targets__[i__] = cvt__7

			case "is_error":
				targets__[i__] = &result__.IsError

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "updated_at":
				targets__[i__] = &result__.UpdatedAt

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

func (q *generatedCheckpointActionQueries) completeCheckpointAction(ctx context.Context, checkpointID CheckpointID, actionID string, results serializable.VList, isError bool) error {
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

	sqlText__ += "UPDATE "
	sqlText__ += "checkpoint_action "
	sqlText__ += "SET "
	sqlText__ += "status = 'complete' , "
	sqlText__ += "results = "
	sqlText__ += vars__.CreatePlaceholder("results", converters.SerializableValueValuer(results))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "is_error = "
	sqlText__ += vars__.CreatePlaceholder("is_error", isError)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE "
	sqlText__ += "checkpoint_id = "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(checkpointID))
	sqlText__ += " "
	sqlText__ += "AND action_id = "
	sqlText__ += vars__.CreatePlaceholder("action_id", actionID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedCheckpointActionQueries) getPendingCount(ctx context.Context, checkpointID CheckpointID) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM checkpoint_action WHERE checkpoint_id = "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(checkpointID))
	sqlText__ += " "
	sqlText__ += "AND status = 'pending' ; "

	var result__ int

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
