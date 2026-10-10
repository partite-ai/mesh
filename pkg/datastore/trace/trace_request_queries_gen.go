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
	sqlText__ += "NOW(), "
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

		cvt__3 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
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
				targets__[i__] = cvt__3

			case "mesh_version_id":
				targets__[i__] = cvt__4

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
