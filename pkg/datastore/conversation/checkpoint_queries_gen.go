// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/common"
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

type CheckpointQueries struct {
	*generatedCheckpointQueries
}

func NewCheckpointQueries(db modelg.DB) CheckpointQueries {
	return CheckpointQueries{&generatedCheckpointQueries{db}}
}

type generatedCheckpointQueries struct {
	db modelg.DB
}

func (q *generatedCheckpointQueries) getDb() modelg.DB {
	return q.db
}

var _ checkpointQueries = (*generatedCheckpointQueries)(nil)

func (q *generatedCheckpointQueries) CreateCheckpoint(ctx context.Context, params *CheckpointCreateParams) (*Checkpoint, error) {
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
	sqlText__ += "checkpoint(conversation_id, request_id, node_id, response_links, parent_id, entry_id, depth, final, failure_error, failure_retry_at, failure_attempt, created_at) "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(params.ConversationID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(params.RequestID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("node_id", params.NodeID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("response_links", converters.JSONValuer(params.ResponseLinks))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("parent_id", converters.OptionalValuer(params.ParentID, func(src__ common.EntityID[Checkpoint]) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("entry_id", converters.OptionalValuer(params.EntryID, func(src__ common.EntityID[Checkpoint]) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("depth", params.Depth)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("final", params.Final)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("failure_error", converters.OptionalValuer(params.FailureError, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("failure_retry_at", converters.OptionalValuer(params.FailureRetryAt, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("failure_attempt", converters.OptionalValuer(params.FailureAttempt, func(src__ int) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", NOW()) "
	sqlText__ += "ON CONFLICT (parent_id) DO NOTHING "
	sqlText__ += "RETURNING *; "

	var result__ Checkpoint

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.RequestID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.ResponseLinks)

	cvt__5 := converters.OptionalScanner(&result__.ParentID, func(dst__ *common.EntityID[Checkpoint]) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__6 := converters.OptionalScanner(&result__.EntryID, func(dst__ *common.EntityID[Checkpoint]) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__9 := converters.OptionalScanner(&result__.FailureError, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.OptionalScanner(&result__.FailureRetryAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__11 := converters.OptionalScanner(&result__.FailureAttempt, func(dst__ *int) sql.Scanner {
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

				case "conversation_id":
					targets__[i__] = cvt__1

				case "request_id":
					targets__[i__] = cvt__2

				case "node_id":
					targets__[i__] = &result__.NodeID

				case "response_links":
					targets__[i__] = cvt__4

				case "parent_id":
					targets__[i__] = cvt__5

				case "entry_id":
					targets__[i__] = cvt__6

				case "depth":
					targets__[i__] = &result__.Depth

				case "final":
					targets__[i__] = &result__.Final

				case "failure_error":
					targets__[i__] = cvt__9

				case "failure_retry_at":
					targets__[i__] = cvt__10

				case "failure_attempt":
					targets__[i__] = cvt__11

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

func (q *generatedCheckpointQueries) FindCheckpoint(ctx context.Context, conversationID ConversationID, checkpointID CheckpointID) (*Checkpoint, error) {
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
	sqlText__ += "checkpoint "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(checkpointID))
	sqlText__ += " "
	sqlText__ += "AND conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ Checkpoint

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.RequestID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.ResponseLinks)

	cvt__5 := converters.OptionalScanner(&result__.ParentID, func(dst__ *common.EntityID[Checkpoint]) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__6 := converters.OptionalScanner(&result__.EntryID, func(dst__ *common.EntityID[Checkpoint]) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__9 := converters.OptionalScanner(&result__.FailureError, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.OptionalScanner(&result__.FailureRetryAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__11 := converters.OptionalScanner(&result__.FailureAttempt, func(dst__ *int) sql.Scanner {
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

				case "conversation_id":
					targets__[i__] = cvt__1

				case "request_id":
					targets__[i__] = cvt__2

				case "node_id":
					targets__[i__] = &result__.NodeID

				case "response_links":
					targets__[i__] = cvt__4

				case "parent_id":
					targets__[i__] = cvt__5

				case "entry_id":
					targets__[i__] = cvt__6

				case "depth":
					targets__[i__] = &result__.Depth

				case "final":
					targets__[i__] = &result__.Final

				case "failure_error":
					targets__[i__] = cvt__9

				case "failure_retry_at":
					targets__[i__] = cvt__10

				case "failure_attempt":
					targets__[i__] = cvt__11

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

func (q *generatedCheckpointQueries) countChildren(ctx context.Context, checkpointID CheckpointID) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM checkpoint WHERE parent_id = "
	sqlText__ += vars__.CreatePlaceholder("checkpoint_id", converters.EntityIDValuer(checkpointID))
	sqlText__ += " "
	sqlText__ += "; "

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

func (q *generatedCheckpointQueries) countSteps(ctx context.Context, requestID ConversationRequestID) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM checkpoint WHERE request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += "AND parent_id IS NOT NULL AND failure_error IS NULL; "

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

func (q *generatedCheckpointQueries) findHistory(ctx context.Context, entryID CheckpointID, depth int) ([]*CheckpointHistoryPart, error) {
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
	sqlText__ += "p.part AS part "
	sqlText__ += "FROM "
	sqlText__ += "checkpoint c "
	sqlText__ += "JOIN checkpoint_part p ON p.checkpoint_id = c.id "
	sqlText__ += "WHERE "
	sqlText__ += "(c.id = "
	sqlText__ += vars__.CreatePlaceholder("entry_id", converters.EntityIDValuer(entryID))
	sqlText__ += " "
	sqlText__ += "OR c.entry_id = "
	sqlText__ += vars__.CreatePlaceholder("entry_id", converters.EntityIDValuer(entryID))
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND c.depth <= "
	sqlText__ += vars__.CreatePlaceholder("depth", depth)
	sqlText__ += " "
	sqlText__ += "ORDER BY "
	sqlText__ += "c.depth, p.idx; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*CheckpointHistoryPart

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

		var result__ CheckpointHistoryPart

		cvt__0 := converters.SerializableValueScanner(&result__.Part)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "part":
				targets__[i__] = cvt__0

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
