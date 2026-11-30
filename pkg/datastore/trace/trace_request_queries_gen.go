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
	"github.com/partite-ai/mesh/pkg/serializable"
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

type TraceRequestQueries struct {
	*generatedTraceRequestQueries
}

func NewTraceRequestQueries(db modelg.DB) TraceRequestQueries {
	return TraceRequestQueries{&generatedTraceRequestQueries{db}}
}

type generatedTraceRequestQueries struct {
	db modelg.DB
}

func (q *generatedTraceRequestQueries) getDb() modelg.DB {
	return q.db
}

var _ traceRequestQueries = (*generatedTraceRequestQueries)(nil)

func (q *generatedTraceRequestQueries) CountRequests(ctx context.Context, traceID TraceID) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM trace_request WHERE trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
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

func (q *generatedTraceRequestQueries) CountRequestsBefore(ctx context.Context, traceID TraceID, requestID TraceRequestID) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM trace_request WHERE trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "AND id < "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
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

func (q *generatedTraceRequestQueries) CreateTraceRequest(ctx context.Context, params *TraceRequestCreateParams) (*TraceRequest, error) {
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

	sqlText__ += "INSERT INTO trace_request ( "
	sqlText__ += "trace_id, "
	sqlText__ += "conversation_request_id, "
	sqlText__ += "created_at, "
	sqlText__ += "status "
	sqlText__ += ") "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(params.TraceID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("conversation_request_id", params.ConversationRequestID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("created_at", params.CreatedAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "'active' "
	sqlText__ += ") RETURNING *; "

	var result__ TraceRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Status, func(dst__ *TraceRequestStatus) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.SerializableValueScanner(&result__.StatusData)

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

				case "trace_id":
					targets__[i__] = cvt__1

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "conversation_request_id":
					targets__[i__] = &result__.ConversationRequestID

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "status":
					targets__[i__] = cvt__5

				case "status_data":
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

func (q *generatedTraceRequestQueries) FindByConversationRequestID(ctx context.Context, conversationRequestID conversation.RequestID) (*TraceRequest, error) {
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
	sqlText__ += "trace_request "
	sqlText__ += "WHERE "
	sqlText__ += "conversation_request_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_request_id", conversationRequestID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Status, func(dst__ *TraceRequestStatus) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.SerializableValueScanner(&result__.StatusData)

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

				case "trace_id":
					targets__[i__] = cvt__1

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "conversation_request_id":
					targets__[i__] = &result__.ConversationRequestID

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "status":
					targets__[i__] = cvt__5

				case "status_data":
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

func (q *generatedTraceRequestQueries) FindByID(ctx context.Context, id TraceRequestID) (*TraceRequest, error) {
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
	sqlText__ += "trace_request "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Status, func(dst__ *TraceRequestStatus) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.SerializableValueScanner(&result__.StatusData)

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

				case "trace_id":
					targets__[i__] = cvt__1

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "conversation_request_id":
					targets__[i__] = &result__.ConversationRequestID

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "status":
					targets__[i__] = cvt__5

				case "status_data":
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

func (q *generatedTraceRequestQueries) FindByTraceID(ctx context.Context, traceID TraceID) ([]*TraceRequest, error) {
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
	sqlText__ += "trace_request "
	sqlText__ += "WHERE "
	sqlText__ += "trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "order by "
	sqlText__ += "id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceRequest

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

		var result__ TraceRequest

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.Status, func(dst__ *TraceRequestStatus) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.SerializableValueScanner(&result__.StatusData)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "trace_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "conversation_request_id":
				targets__[i__] = &result__.ConversationRequestID

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "status":
				targets__[i__] = cvt__5

			case "status_data":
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

func (q *generatedTraceRequestQueries) FindRequestByIndex(ctx context.Context, traceID TraceID, requestIndex int) (*TraceRequest, error) {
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

	sqlText__ += "SELECT * FROM trace_request WHERE trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC LIMIT 1 OFFSET "
	sqlText__ += vars__.CreatePlaceholder("request_index", requestIndex)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Status, func(dst__ *TraceRequestStatus) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.SerializableValueScanner(&result__.StatusData)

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

				case "trace_id":
					targets__[i__] = cvt__1

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "conversation_request_id":
					targets__[i__] = &result__.ConversationRequestID

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "status":
					targets__[i__] = cvt__5

				case "status_data":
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

func (q *generatedTraceRequestQueries) FindRequestByScopedConversationID(ctx context.Context, traceID TraceID, conversationRequestID conversation.RequestID) (*TraceRequest, error) {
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

	sqlText__ += "SELECT * FROM trace_request WHERE trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "AND conversation_request_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_request_id", conversationRequestID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Status, func(dst__ *TraceRequestStatus) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.SerializableValueScanner(&result__.StatusData)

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

				case "trace_id":
					targets__[i__] = cvt__1

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "conversation_request_id":
					targets__[i__] = &result__.ConversationRequestID

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "status":
					targets__[i__] = cvt__5

				case "status_data":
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

func (q *generatedTraceRequestQueries) FindRequestCosts(ctx context.Context, traceID TraceID, params *TraceRequestLookupParams) ([]TraceRequestCostRow, error) {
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

	sqlText__ += "SELECT r.id AS request_id, "
	sqlText__ += "SUM(CASE WHEN mt.cost_total >= -1.7976931348623157e308 "
	sqlText__ += "AND mt.cost_total <= 1.7976931348623157e308 "
	sqlText__ += "THEN mt.cost_total ELSE NULL END) AS cost_total, "
	sqlText__ += "SUM(mt.tokens_in) AS tokens_in, SUM(mt.tokens_out) AS tokens_out, "
	sqlText__ += "SUM(mt.tokens_total) AS tokens_total, SUM(mt.tokens_uncached_in) AS tokens_uncached_in, "
	sqlText__ += "SUM(mt.tokens_cache_read) AS tokens_cache_read, SUM(mt.tokens_cache_write) AS tokens_cache_write, "
	sqlText__ += "SUM(mt.tokens_reasoning) AS tokens_reasoning "
	sqlText__ += "FROM trace_request r "
	sqlText__ += "LEFT JOIN trace_hop h ON h.trace_request_id = r.id "
	sqlText__ += "LEFT JOIN trace_message m ON m.hop_id = h.id "
	sqlText__ += "LEFT JOIN trace_model mt ON mt.id = ( "
	sqlText__ += "SELECT MAX(mt2.id) FROM trace_model mt2 WHERE mt2.trace_message_id = m.id "
	sqlText__ += ") "
	sqlText__ += "WHERE r.trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "AND r.id IN ( "
	sqlText__ += collectErr__(params.RequestIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "GROUP BY r.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []TraceRequestCostRow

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

		var result__ TraceRequestCostRow

		cvt__0 := converters.EntityIDScanner(&result__.RequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.OptionalScanner(&result__.CostTotal, func(dst__ *float64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.OptionalScanner(&result__.TokensIn, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.OptionalScanner(&result__.TokensOut, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.OptionalScanner(&result__.TokensTotal, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.TokensUncachedIn, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.TokensCacheRead, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.OptionalScanner(&result__.TokensCacheWrite, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.OptionalScanner(&result__.TokensReasoning, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "request_id":
				targets__[i__] = cvt__0

			case "cost_total":
				targets__[i__] = cvt__1

			case "tokens_in":
				targets__[i__] = cvt__2

			case "tokens_out":
				targets__[i__] = cvt__3

			case "tokens_total":
				targets__[i__] = cvt__4

			case "tokens_uncached_in":
				targets__[i__] = cvt__5

			case "tokens_cache_read":
				targets__[i__] = cvt__6

			case "tokens_cache_write":
				targets__[i__] = cvt__7

			case "tokens_reasoning":
				targets__[i__] = cvt__8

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

func (q *generatedTraceRequestQueries) FindRequestDurations(ctx context.Context, traceID TraceID, params *TraceRequestLookupParams) ([]TraceRequestDurationRow, error) {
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

	sqlText__ += "SELECT r.id AS request_id, r.created_at, MAX(m.created_at) AS latest_message_at "
	sqlText__ += "FROM trace_request r "
	sqlText__ += "LEFT JOIN trace_hop h ON h.trace_request_id = r.id "
	sqlText__ += "LEFT JOIN trace_message m ON m.hop_id = h.id "
	sqlText__ += "WHERE r.trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "AND r.id IN ( "
	sqlText__ += collectErr__(params.RequestIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "GROUP BY r.id, r.created_at; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []TraceRequestDurationRow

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

		var result__ TraceRequestDurationRow

		cvt__0 := converters.EntityIDScanner(&result__.RequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.OptionalScanner(&result__.LatestMessageAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "request_id":
				targets__[i__] = cvt__0

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "latest_message_at":
				targets__[i__] = cvt__2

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

func (q *generatedTraceRequestQueries) FindRequestPage(ctx context.Context, traceID TraceID, afterID optional.Optional[TraceRequestID], limit int) ([]*TraceRequest, error) {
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

	sqlText__ += "SELECT * FROM trace_request "
	sqlText__ += "WHERE trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	if afterID.IsSet() {
		sqlText__ += "AND id > "
		sqlText__ += vars__.CreatePlaceholder("after_id", converters.OptionalValuer(afterID, func(src__ TraceRequestID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY id ASC "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceRequest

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

		var result__ TraceRequest

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.TraceID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.Status, func(dst__ *TraceRequestStatus) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.SerializableValueScanner(&result__.StatusData)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "trace_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "conversation_request_id":
				targets__[i__] = &result__.ConversationRequestID

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "status":
				targets__[i__] = cvt__5

			case "status_data":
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

func (q *generatedTraceRequestQueries) FindTraceRequestsByConversationRequestIDs(ctx context.Context, params *TraceRequestLookupParams) ([]TraceRequestSnapshotRow, error) {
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
	sqlText__ += "r.conversation_request_id, t.conversation_id, "
	sqlText__ += "r.id AS trace_request_id, "
	sqlText__ += "s.mesh_id, "
	sqlText__ += "s.mesh_version_id, "
	sqlText__ += "s.mesh_version_ordinal "
	sqlText__ += "FROM "
	sqlText__ += "trace_request r "
	sqlText__ += "JOIN "
	sqlText__ += "trace t ON t.id = r.trace_id "
	sqlText__ += "JOIN "
	sqlText__ += "trace_snapshot s ON s.id = t.snapshot_id "
	sqlText__ += "WHERE "
	sqlText__ += "r.conversation_request_id IN ( "
	sqlText__ += collectErr__(params.RequestIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") ; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []TraceRequestSnapshotRow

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

		var result__ TraceRequestSnapshotRow

		cvt__2 := converters.EntityIDScanner(&result__.TraceRequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "conversation_request_id":
				targets__[i__] = &result__.ConversationRequestID

			case "conversation_id":
				targets__[i__] = &result__.ConversationID

			case "trace_request_id":
				targets__[i__] = cvt__2

			case "mesh_id":
				targets__[i__] = &result__.MeshID

			case "mesh_version_id":
				targets__[i__] = &result__.MeshVersionID

			case "mesh_version_ordinal":
				targets__[i__] = &result__.MeshVersionOrdinal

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

func (q *generatedTraceRequestQueries) SetTraceRequestStatus(ctx context.Context, conversationRequestID conversation.RequestID, status optional.Optional[TraceRequestStatus], statusData serializable.Value) error {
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

	sqlText__ += "UPDATE trace_request "
	sqlText__ += "SET status = "
	sqlText__ += vars__.CreatePlaceholder("status", converters.OptionalValuer(status, func(src__ TraceRequestStatus) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", status_data = "
	sqlText__ += vars__.CreatePlaceholder("status_data", converters.SerializableValueValuer(statusData))
	sqlText__ += " "
	sqlText__ += "WHERE conversation_request_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_request_id", conversationRequestID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
