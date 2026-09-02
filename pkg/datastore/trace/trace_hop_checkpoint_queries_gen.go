// Generated source. DO NOT EDIT
package trace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type TraceHopCheckpointQueries struct {
	*generatedTraceHopCheckpointQueries
}

func NewTraceHopCheckpointQueries(db modelg.DB) TraceHopCheckpointQueries {
	return TraceHopCheckpointQueries{&generatedTraceHopCheckpointQueries{db}}
}

type generatedTraceHopCheckpointQueries struct {
	db modelg.DB
}

func (q *generatedTraceHopCheckpointQueries) getDb() modelg.DB {
	return q.db
}

var _ traceHopCheckpointQueries = (*generatedTraceHopCheckpointQueries)(nil)

func (q *generatedTraceHopCheckpointQueries) CreateTraceHopCheckpoint(ctx context.Context, hopID TraceHopID, checkpointID checkpoint.ID) (*TraceHopCheckpoint, error) {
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

	sqlText__ += "INSERT INTO trace_hop_checkpoint ( "
	sqlText__ += "hop_id, "
	sqlText__ += "checkpoint_id, "
	sqlText__ += "created_at "
	sqlText__ += ") "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("hop_id", converters.EntityIDValuer(hopID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", checkpointID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ TraceHopCheckpoint

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.HopID, func(dst__ *int64) sql.Scanner {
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

				case "id":
					targets__[i__] = cvt__0

				case "hop_id":
					targets__[i__] = cvt__1

				case "checkpoint_id":
					targets__[i__] = &result__.CheckpointID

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

func (q *generatedTraceHopCheckpointQueries) FindHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (*TraceHopCheckpoint, error) {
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
	sqlText__ += "trace_hop_checkpoint "
	sqlText__ += "WHERE "
	sqlText__ += "checkpoint_id = "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", checkpointID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceHopCheckpoint

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.HopID, func(dst__ *int64) sql.Scanner {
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

				case "id":
					targets__[i__] = cvt__0

				case "hop_id":
					targets__[i__] = cvt__1

				case "checkpoint_id":
					targets__[i__] = &result__.CheckpointID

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
