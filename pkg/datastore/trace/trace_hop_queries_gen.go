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

type TraceHopQueries struct {
	*generatedTraceHopQueries
}

func NewTraceHopQueries(db modelg.DB) TraceHopQueries {
	return TraceHopQueries{&generatedTraceHopQueries{db}}
}

type generatedTraceHopQueries struct {
	db modelg.DB
}

func (q *generatedTraceHopQueries) getDb() modelg.DB {
	return q.db
}

var _ traceHopQueries = (*generatedTraceHopQueries)(nil)

func (q *generatedTraceHopQueries) CreateTraceHop(ctx context.Context, params *TraceHopCreateParams) (*TraceHop, error) {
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

	sqlText__ += "INSERT INTO trace_hop ( "
	sqlText__ += "link_id, "
	sqlText__ += "trace_request_id, "
	sqlText__ += "parent_id, "
	sqlText__ += "action_id, "
	sqlText__ += "created_at "
	sqlText__ += ") "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("link_id", params.LinkID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("trace_request_id", converters.EntityIDValuer(params.TraceRequestID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("parent_id", converters.OptionalValuer(params.ParentID, func(src__ TraceHopID) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("action_id", params.ActionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("created_at", params.CreatedAt)
	sqlText__ += " "
	sqlText__ += ") RETURNING *; "

	var result__ TraceHop

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.OptionalScanner(&result__.ParentID, func(dst__ *TraceHopID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__3 := converters.EntityIDScanner(&result__.TraceRequestID, func(dst__ *int64) sql.Scanner {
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

				case "parent_id":
					targets__[i__] = cvt__1

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "trace_request_id":
					targets__[i__] = cvt__3

				case "link_id":
					targets__[i__] = &result__.LinkID

				case "action_id":
					targets__[i__] = &result__.ActionID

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

func (q *generatedTraceHopQueries) FetchRootHopsByTraceRequestIDs(ctx context.Context, traceRequestIDs modelg.InValues) ([]*TraceHop, error) {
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
	sqlText__ += "trace_hop "
	sqlText__ += "WHERE "
	sqlText__ += "trace_request_id IN ( "
	sqlText__ += collectErr__(traceRequestIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "AND "
	sqlText__ += "parent_id IS NULL; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceHop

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

		var result__ TraceHop

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.OptionalScanner(&result__.ParentID, func(dst__ *TraceHopID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__3 := converters.EntityIDScanner(&result__.TraceRequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "parent_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "trace_request_id":
				targets__[i__] = cvt__3

			case "link_id":
				targets__[i__] = &result__.LinkID

			case "action_id":
				targets__[i__] = &result__.ActionID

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

func (q *generatedTraceHopQueries) FindByID(ctx context.Context, id TraceHopID) (*TraceHop, error) {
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
	sqlText__ += "trace_hop "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TraceHop

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.OptionalScanner(&result__.ParentID, func(dst__ *TraceHopID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__3 := converters.EntityIDScanner(&result__.TraceRequestID, func(dst__ *int64) sql.Scanner {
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

				case "parent_id":
					targets__[i__] = cvt__1

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "trace_request_id":
					targets__[i__] = cvt__3

				case "link_id":
					targets__[i__] = &result__.LinkID

				case "action_id":
					targets__[i__] = &result__.ActionID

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

func (q *generatedTraceHopQueries) FindByParentID(ctx context.Context, parentID TraceHopID) ([]*TraceHop, error) {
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
	sqlText__ += "trace_hop "
	sqlText__ += "WHERE "
	sqlText__ += "parent_id = "
	sqlText__ += vars__.CreatePlaceholder("parent_id", converters.EntityIDValuer(parentID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceHop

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

		var result__ TraceHop

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.OptionalScanner(&result__.ParentID, func(dst__ *TraceHopID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__3 := converters.EntityIDScanner(&result__.TraceRequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "parent_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "trace_request_id":
				targets__[i__] = cvt__3

			case "link_id":
				targets__[i__] = &result__.LinkID

			case "action_id":
				targets__[i__] = &result__.ActionID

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

func (q *generatedTraceHopQueries) FindByTraceID(ctx context.Context, traceID TraceID) ([]*TraceHop, error) {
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

	sqlText__ += "SELECT h.* "
	sqlText__ += "FROM trace_hop h "
	sqlText__ += "JOIN trace_request r ON r.id = h.trace_request_id "
	sqlText__ += "WHERE r.trace_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_id", converters.EntityIDValuer(traceID))
	sqlText__ += " "
	sqlText__ += "ORDER BY h.id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceHop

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

		var result__ TraceHop

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.OptionalScanner(&result__.ParentID, func(dst__ *TraceHopID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__3 := converters.EntityIDScanner(&result__.TraceRequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "parent_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "trace_request_id":
				targets__[i__] = cvt__3

			case "link_id":
				targets__[i__] = &result__.LinkID

			case "action_id":
				targets__[i__] = &result__.ActionID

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

func (q *generatedTraceHopQueries) FindByTraceRequestID(ctx context.Context, traceRequestID TraceRequestID) ([]*TraceHop, error) {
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
	sqlText__ += "trace_hop "
	sqlText__ += "WHERE "
	sqlText__ += "trace_request_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_request_id", converters.EntityIDValuer(traceRequestID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TraceHop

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

		var result__ TraceHop

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.OptionalScanner(&result__.ParentID, func(dst__ *TraceHopID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__3 := converters.EntityIDScanner(&result__.TraceRequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "parent_id":
				targets__[i__] = cvt__1

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "trace_request_id":
				targets__[i__] = cvt__3

			case "link_id":
				targets__[i__] = &result__.LinkID

			case "action_id":
				targets__[i__] = &result__.ActionID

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

func (q *generatedTraceHopQueries) FindInputHopID(ctx context.Context, traceRequestID TraceRequestID) (*string, error) {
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
	sqlText__ += "link_id "
	sqlText__ += "FROM "
	sqlText__ += "trace_hop "
	sqlText__ += "WHERE "
	sqlText__ += "parent_id = ( "
	sqlText__ += "SELECT "
	sqlText__ += "id "
	sqlText__ += "FROM "
	sqlText__ += "trace_hop "
	sqlText__ += "WHERE "
	sqlText__ += "trace_request_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_request_id", converters.EntityIDValuer(traceRequestID))
	sqlText__ += " "
	sqlText__ += "AND "
	sqlText__ += "parent_id IS NULL "
	sqlText__ += "); "

	var result__ string

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return &result__, err__
		}

		if targets__ == nil {

			targets__ = []any{

				&result__,
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return &result__, err
		}
		return &result__, nil
	}

	return &result__, sql.ErrNoRows

}

func (q *generatedTraceHopQueries) FindRootHopByTraceRequestID(ctx context.Context, traceRequestID TraceRequestID) (*TraceHop, error) {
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
	sqlText__ += "trace_hop "
	sqlText__ += "WHERE "
	sqlText__ += "trace_request_id = "
	sqlText__ += vars__.CreatePlaceholder("trace_request_id", converters.EntityIDValuer(traceRequestID))
	sqlText__ += " "
	sqlText__ += "AND "
	sqlText__ += "parent_id IS NULL; "

	var result__ TraceHop

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.OptionalScanner(&result__.ParentID, func(dst__ *TraceHopID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__3 := converters.EntityIDScanner(&result__.TraceRequestID, func(dst__ *int64) sql.Scanner {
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

				case "parent_id":
					targets__[i__] = cvt__1

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "trace_request_id":
					targets__[i__] = cvt__3

				case "link_id":
					targets__[i__] = &result__.LinkID

				case "action_id":
					targets__[i__] = &result__.ActionID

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
