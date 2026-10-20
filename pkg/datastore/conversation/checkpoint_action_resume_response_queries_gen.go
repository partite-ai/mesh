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

type CheckpointActionResumeResponseQueries struct {
	*generatedCheckpointActionResumeResponseQueries
}

func NewCheckpointActionResumeResponseQueries(db modelg.DB) CheckpointActionResumeResponseQueries {
	return CheckpointActionResumeResponseQueries{&generatedCheckpointActionResumeResponseQueries{db}}
}

type generatedCheckpointActionResumeResponseQueries struct {
	db modelg.DB
}

func (q *generatedCheckpointActionResumeResponseQueries) getDb() modelg.DB {
	return q.db
}

var _ checkpointActionResumeResponseQueries = (*generatedCheckpointActionResumeResponseQueries)(nil)

func (q *generatedCheckpointActionResumeResponseQueries) findCheckpointActionResumeResponses(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointActionResumeResponse, error) {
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

	sqlText__ += "SELECT * FROM checkpoint_action_resume_response WHERE checkpoint_id = "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(checkpointID))
	sqlText__ += " "
	sqlText__ += "ORDER BY action_id, seq; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*CheckpointActionResumeResponse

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

		var result__ CheckpointActionResumeResponse

		cvt__0 := converters.EntityIDScanner(&result__.CheckpointID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.SerializableValueScanner(&result__.Response)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "checkpoint_id":
				targets__[i__] = cvt__0

			case "action_id":
				targets__[i__] = &result__.ActionID

			case "seq":
				targets__[i__] = &result__.Seq

			case "response":
				targets__[i__] = cvt__3

			case "is_error":
				targets__[i__] = &result__.IsError

			case "created_at":
				targets__[i__] = &result__.CreatedAt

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

func (q *generatedCheckpointActionResumeResponseQueries) insertCheckpointActionResumeResponse(ctx context.Context, checkpointID CheckpointID, actionID string, seq int, response serializable.Value, isError bool) (*CheckpointActionResumeResponse, error) {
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
	sqlText__ += "checkpoint_action_resume_response(checkpoint_id, action_id, seq, response, is_error, created_at) "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(checkpointID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("action_id", actionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("seq", seq)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("response", converters.SerializableValueValuer(response))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("is_error", isError)
	sqlText__ += " "
	sqlText__ += ", NOW()) "
	sqlText__ += "ON CONFLICT (checkpoint_id, action_id, seq) DO NOTHING "
	sqlText__ += "RETURNING *; "

	var result__ CheckpointActionResumeResponse

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.CheckpointID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.SerializableValueScanner(&result__.Response)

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

				case "checkpoint_id":
					targets__[i__] = cvt__0

				case "action_id":
					targets__[i__] = &result__.ActionID

				case "seq":
					targets__[i__] = &result__.Seq

				case "response":
					targets__[i__] = cvt__3

				case "is_error":
					targets__[i__] = &result__.IsError

				case "created_at":
					targets__[i__] = &result__.CreatedAt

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
