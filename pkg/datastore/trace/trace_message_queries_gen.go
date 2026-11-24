// Generated source. DO NOT EDIT
package trace

import (
	"context"
	"database/sql"
	"database/sql/driver"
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

type TraceMessageQueries struct {
	*generatedTraceMessageQueries
}

func NewTraceMessageQueries(db modelg.DB) TraceMessageQueries {
	return TraceMessageQueries{&generatedTraceMessageQueries{db}}
}

type generatedTraceMessageQueries struct {
	db modelg.DB
}

func (q *generatedTraceMessageQueries) getDb() modelg.DB {
	return q.db
}

var _ traceMessageQueries = (*generatedTraceMessageQueries)(nil)

func (q *generatedTraceMessageQueries) CreateTraceMessage(ctx context.Context, params *TraceMessageCreateParams) (*TraceMessage, error) {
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

	sqlText__ += "INSERT INTO trace_message ( "
	sqlText__ += "hop_id, "
	sqlText__ += "message_role, "
	sqlText__ += "message_parts, "
	sqlText__ += "is_error, "
	sqlText__ += "error_message, "
	sqlText__ += "created_at "
	sqlText__ += ") "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("hop_id", converters.EntityIDValuer(params.HopID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("message_role", params.MessageRole)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("message_parts", converters.SerializableValueValuer(params.MessageParts))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("is_error", params.IsError)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("error_message", converters.OptionalValuer(params.ErrorMessage, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("created_at", params.CreatedAt)
	sqlText__ += " "
	sqlText__ += ") RETURNING *; "

	var result__ TraceMessage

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

	cvt__4 := converters.SerializableValueScanner(&result__.MessageParts)

	cvt__6 := converters.OptionalScanner(&result__.ErrorMessage, func(dst__ *string) sql.Scanner {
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

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "message_role":
					targets__[i__] = &result__.MessageRole

				case "message_parts":
					targets__[i__] = cvt__4

				case "is_error":
					targets__[i__] = &result__.IsError

				case "error_message":
					targets__[i__] = cvt__6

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

func (q *generatedTraceMessageQueries) FindByHopID(ctx context.Context, hopID TraceHopID) ([]*TraceMessage, error) {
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
	sqlText__ += "trace_message "
	sqlText__ += "WHERE "
	sqlText__ += "hop_id = "
	sqlText__ += vars__.CreatePlaceholder("hop_id", converters.EntityIDValuer(hopID))
	sqlText__ += " "
	sqlText__ += "ORDER BY "
	sqlText__ += "id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceMessage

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

		var result__ TraceMessage

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.HopID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.SerializableValueScanner(&result__.MessageParts)

		cvt__6 := converters.OptionalScanner(&result__.ErrorMessage, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "hop_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "message_role":
				targets__[i__] = &result__.MessageRole

			case "message_parts":
				targets__[i__] = cvt__4

			case "is_error":
				targets__[i__] = &result__.IsError

			case "error_message":
				targets__[i__] = cvt__6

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

func (q *generatedTraceMessageQueries) FindByID(ctx context.Context, id TraceMessageID) (*TraceMessage, error) {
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

	sqlText__ += "SELECT * FROM trace_message WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceMessage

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

	cvt__4 := converters.SerializableValueScanner(&result__.MessageParts)

	cvt__6 := converters.OptionalScanner(&result__.ErrorMessage, func(dst__ *string) sql.Scanner {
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

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "message_role":
					targets__[i__] = &result__.MessageRole

				case "message_parts":
					targets__[i__] = cvt__4

				case "is_error":
					targets__[i__] = &result__.IsError

				case "error_message":
					targets__[i__] = cvt__6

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

func (q *generatedTraceMessageQueries) FindByTraceID(ctx context.Context, traceID TraceID) ([]*TraceMessage, error) {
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

	sqlText__ += "SELECT m.* "
	sqlText__ += "FROM trace_message m "
	sqlText__ += "JOIN trace_hop h ON h.id = m.hop_id "
	sqlText__ += "JOIN trace_request r ON r.id = h.trace_request_id "
	sqlText__ += "WHERE r.trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "ORDER BY m.id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceMessage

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

		var result__ TraceMessage

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.HopID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.SerializableValueScanner(&result__.MessageParts)

		cvt__6 := converters.OptionalScanner(&result__.ErrorMessage, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "hop_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "message_role":
				targets__[i__] = &result__.MessageRole

			case "message_parts":
				targets__[i__] = cvt__4

			case "is_error":
				targets__[i__] = &result__.IsError

			case "error_message":
				targets__[i__] = cvt__6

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

func (q *generatedTraceMessageQueries) FindByTraceRequestID(ctx context.Context, traceRequestID TraceRequestID) ([]*TraceMessage, error) {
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

	sqlText__ += "SELECT m.* FROM trace_message m "
	sqlText__ += "JOIN trace_hop h ON h.id = m.hop_id "
	sqlText__ += "WHERE h.trace_request_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_request_id", converters.EntityIDValuer(traceRequestID))
	sqlText__ += " "
	sqlText__ += "ORDER BY m.id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceMessage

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

		var result__ TraceMessage

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.HopID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.SerializableValueScanner(&result__.MessageParts)

		cvt__6 := converters.OptionalScanner(&result__.ErrorMessage, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "hop_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "message_role":
				targets__[i__] = &result__.MessageRole

			case "message_parts":
				targets__[i__] = cvt__4

			case "is_error":
				targets__[i__] = &result__.IsError

			case "error_message":
				targets__[i__] = cvt__6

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
