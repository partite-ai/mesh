// Generated source. DO NOT EDIT
package configuration

import (
	"context"
	"database/sql"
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

type BoundaryModificationSetArgumentQueries struct {
	*generatedBoundaryModificationSetArgumentQueries
}

func NewBoundaryModificationSetArgumentQueries(db modelg.DB) BoundaryModificationSetArgumentQueries {
	return BoundaryModificationSetArgumentQueries{&generatedBoundaryModificationSetArgumentQueries{db}}
}

type generatedBoundaryModificationSetArgumentQueries struct {
	db modelg.DB
}

func (q *generatedBoundaryModificationSetArgumentQueries) getDb() modelg.DB {
	return q.db
}

var _ boundaryModificationSetArgumentQueries = (*generatedBoundaryModificationSetArgumentQueries)(nil)

func (q *generatedBoundaryModificationSetArgumentQueries) CreateBoundaryModificationSetArgument(ctx context.Context, modificationID BoundaryModificationID, name string, expression string) (*BoundaryModificationSetArgument, error) {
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

	sqlText__ += "INSERT INTO boundary_modification_set_argument ( "
	sqlText__ += "modification_id, "
	sqlText__ += "name, "
	sqlText__ += "expression "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("modification_id", converters.EntityIDValuer(modificationID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("expression", expression)
	sqlText__ += " "
	sqlText__ += ") RETURNING *; "

	var result__ BoundaryModificationSetArgument

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ModificationID, func(dst__ *int64) sql.Scanner {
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

				case "modification_id":
					targets__[i__] = cvt__1

				case "name":
					targets__[i__] = &result__.Name

				case "expression":
					targets__[i__] = &result__.Expression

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

func (q *generatedBoundaryModificationSetArgumentQueries) FindBoundaryModificationSetArguments(ctx context.Context, boundaryID BoundaryID) ([]*BoundaryModificationSetArgument, error) {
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

	sqlText__ += "SELECT a.* FROM boundary_modification_set_argument a "
	sqlText__ += "JOIN boundary_modification m ON m.id = a.modification_id "
	sqlText__ += "WHERE m.boundary_id = "
	sqlText__ += vars__.CreatePlaceholder("boundary_id", converters.EntityIDValuer(boundaryID))
	sqlText__ += " "
	sqlText__ += "ORDER BY a.modification_id ASC, a.name ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*BoundaryModificationSetArgument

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

		var result__ BoundaryModificationSetArgument

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ModificationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "modification_id":
				targets__[i__] = cvt__1

			case "name":
				targets__[i__] = &result__.Name

			case "expression":
				targets__[i__] = &result__.Expression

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
