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

type TraceModelQueries struct {
	*generatedTraceModelQueries
}

func NewTraceModelQueries(db modelg.DB) TraceModelQueries {
	return TraceModelQueries{&generatedTraceModelQueries{db}}
}

type generatedTraceModelQueries struct {
	db modelg.DB
}

func (q *generatedTraceModelQueries) getDb() modelg.DB {
	return q.db
}

var _ traceModelQueries = (*generatedTraceModelQueries)(nil)

func (q *generatedTraceModelQueries) CreateTraceModel(ctx context.Context, params *TraceModelCreateParams) (*TraceModel, error) {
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

	sqlText__ += "INSERT INTO trace_model ( "
	sqlText__ += "trace_message_id, "
	sqlText__ += "time_start, "
	sqlText__ += "time_end, "
	sqlText__ += "provider_type, "
	sqlText__ += "tokens_in, "
	sqlText__ += "tokens_out, "
	sqlText__ += "model_name, "
	sqlText__ += "config, "
	sqlText__ += "usage, "
	sqlText__ += "created_at "
	sqlText__ += ") "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("trace_message_id", converters.EntityIDValuer(params.TraceMessageID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("time_start", params.TimeStart)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("time_end", params.TimeEnd)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("provider_type", params.ProviderType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tokens_in", converters.OptionalValuer(params.TokensIn, func(src__ int) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tokens_out", converters.OptionalValuer(params.TokensOut, func(src__ int) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("model_name", converters.OptionalValuer(params.ModelName, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("config", converters.JSONValuer(params.Config))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("usage", converters.JSONValuer(params.Usage))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ TraceModel

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.TraceMessageID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.TokensIn, func(dst__ *int) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.TokensOut, func(dst__ *int) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.ModelName, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.JSONScanner(&result__.Config)

	cvt__9 := converters.JSONScanner(&result__.Usage)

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

				case "trace_message_id":
					targets__[i__] = cvt__1

				case "time_start":
					targets__[i__] = &result__.TimeStart

				case "time_end":
					targets__[i__] = &result__.TimeEnd

				case "provider_type":
					targets__[i__] = &result__.ProviderType

				case "tokens_in":
					targets__[i__] = cvt__5

				case "tokens_out":
					targets__[i__] = cvt__6

				case "model_name":
					targets__[i__] = cvt__7

				case "config":
					targets__[i__] = cvt__8

				case "usage":
					targets__[i__] = cvt__9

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

func (q *generatedTraceModelQueries) FindByTraceMessageID(ctx context.Context, traceMessageID TraceMessageID) (*TraceModel, error) {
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
	sqlText__ += "trace_model "
	sqlText__ += "WHERE "
	sqlText__ += "trace_message_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_message_id", converters.EntityIDValuer(traceMessageID))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceModel

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.TraceMessageID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.TokensIn, func(dst__ *int) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.TokensOut, func(dst__ *int) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.ModelName, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.JSONScanner(&result__.Config)

	cvt__9 := converters.JSONScanner(&result__.Usage)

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

				case "trace_message_id":
					targets__[i__] = cvt__1

				case "time_start":
					targets__[i__] = &result__.TimeStart

				case "time_end":
					targets__[i__] = &result__.TimeEnd

				case "provider_type":
					targets__[i__] = &result__.ProviderType

				case "tokens_in":
					targets__[i__] = cvt__5

				case "tokens_out":
					targets__[i__] = cvt__6

				case "model_name":
					targets__[i__] = cvt__7

				case "config":
					targets__[i__] = cvt__8

				case "usage":
					targets__[i__] = cvt__9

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
