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

type BoundaryRuleQueries struct {
	*generatedBoundaryRuleQueries
}

func NewBoundaryRuleQueries(db modelg.DB) BoundaryRuleQueries {
	return BoundaryRuleQueries{&generatedBoundaryRuleQueries{db}}
}

type generatedBoundaryRuleQueries struct {
	db modelg.DB
}

func (q *generatedBoundaryRuleQueries) getDb() modelg.DB {
	return q.db
}

var _ boundaryRuleQueries = (*generatedBoundaryRuleQueries)(nil)

func (q *generatedBoundaryRuleQueries) CreateBoundaryRule(ctx context.Context, boundaryID BoundaryID, position int, name string, action string, whenExpression optional.Optional[string], effect string, message optional.Optional[string], reportOnly bool) (*BoundaryRule, error) {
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

	sqlText__ += "INSERT INTO boundary_rule ( "
	sqlText__ += "boundary_id, "
	sqlText__ += "position, "
	sqlText__ += "name, "
	sqlText__ += "action, "
	sqlText__ += "when_expression, "
	sqlText__ += "effect, "
	sqlText__ += "message, "
	sqlText__ += "report_only "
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
	sqlText__ += vars__.CreatePlaceholder("effect", effect)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("message", converters.OptionalValuer(message, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("report_only", reportOnly)
	sqlText__ += " "
	sqlText__ += ") RETURNING *; "

	var result__ BoundaryRule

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

	cvt__7 := converters.OptionalScanner(&result__.Message, func(dst__ *string) sql.Scanner {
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

				case "effect":
					targets__[i__] = &result__.Effect

				case "message":
					targets__[i__] = cvt__7

				case "report_only":
					targets__[i__] = &result__.ReportOnly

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

func (q *generatedBoundaryRuleQueries) DeleteBoundaryRules(ctx context.Context, boundaryID BoundaryID) error {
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

	sqlText__ += "DELETE FROM boundary_rule WHERE boundary_id = "
	sqlText__ += vars__.CreatePlaceholder("boundary_id", converters.EntityIDValuer(boundaryID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedBoundaryRuleQueries) FindBoundaryRules(ctx context.Context, boundaryID BoundaryID) ([]*BoundaryRule, error) {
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

	sqlText__ += "SELECT * FROM boundary_rule WHERE boundary_id = "
	sqlText__ += vars__.CreatePlaceholder("boundary_id", converters.EntityIDValuer(boundaryID))
	sqlText__ += " "
	sqlText__ += "ORDER BY position ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*BoundaryRule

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

		var result__ BoundaryRule

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.BoundaryID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.WhenExpression, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.OptionalScanner(&result__.Message, func(dst__ *string) sql.Scanner {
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

			case "effect":
				targets__[i__] = &result__.Effect

			case "message":
				targets__[i__] = cvt__7

			case "report_only":
				targets__[i__] = &result__.ReportOnly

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
