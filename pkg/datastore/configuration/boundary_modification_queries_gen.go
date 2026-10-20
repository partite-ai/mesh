// Generated source. DO NOT EDIT
package configuration

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type BoundaryModificationQueries struct {
	*generatedBoundaryModificationQueries
}

func NewBoundaryModificationQueries(db modelg.DB) BoundaryModificationQueries {
	return BoundaryModificationQueries{&generatedBoundaryModificationQueries{db}}
}

type generatedBoundaryModificationQueries struct {
	db modelg.DB
}

func (q *generatedBoundaryModificationQueries) getDb() modelg.DB {
	return q.db
}

var _ boundaryModificationQueries = (*generatedBoundaryModificationQueries)(nil)

func (q *generatedBoundaryModificationQueries) CreateBoundaryModification(ctx context.Context, boundaryID BoundaryID, position int, name string, action string, whenExpression optional.Optional[string], setTracingExpression optional.Optional[string]) (*BoundaryModification, error) {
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

	sqlText__ += "INSERT INTO boundary_modification ( "
	sqlText__ += "boundary_id, "
	sqlText__ += "position, "
	sqlText__ += "name, "
	sqlText__ += "action, "
	sqlText__ += "when_expression, "
	sqlText__ += "set_tracing_expression "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("boundary_id", converters.EntityIDValuer(boundaryID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("position", position)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("action", action)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("when_expression", converters.OptionalValuer(whenExpression, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("set_tracing_expression", converters.OptionalValuer(setTracingExpression, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ") RETURNING *; "

	var result__ BoundaryModification

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.BoundaryID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.WhenExpression, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.SetTracingExpression, func(dst__ *string) sql.Scanner {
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

				case "boundary_id":
					targets__[i__] = cvt__1

				case "position":
					targets__[i__] = &result__.Position

				case "name":
					targets__[i__] = &result__.Name

				case "action":
					targets__[i__] = &result__.Action

				case "when_expression":
					targets__[i__] = cvt__5

				case "set_tracing_expression":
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

func (q *generatedBoundaryModificationQueries) DeleteBoundaryModifications(ctx context.Context, boundaryID BoundaryID) error {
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

	sqlText__ += "DELETE FROM boundary_modification WHERE boundary_id = "
	sqlText__ += vars__.CreatePlaceholder("boundary_id", converters.EntityIDValuer(boundaryID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedBoundaryModificationQueries) FindBoundaryModifications(ctx context.Context, boundaryID BoundaryID) ([]*BoundaryModification, error) {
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

	sqlText__ += "SELECT * FROM boundary_modification WHERE boundary_id = "
	sqlText__ += vars__.CreatePlaceholder("boundary_id", converters.EntityIDValuer(boundaryID))
	sqlText__ += " "
	sqlText__ += "ORDER BY position ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*BoundaryModification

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

		var result__ BoundaryModification

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.BoundaryID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.WhenExpression, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.SetTracingExpression, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "boundary_id":
				targets__[i__] = cvt__1

			case "position":
				targets__[i__] = &result__.Position

			case "name":
				targets__[i__] = &result__.Name

			case "action":
				targets__[i__] = &result__.Action

			case "when_expression":
				targets__[i__] = cvt__5

			case "set_tracing_expression":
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
