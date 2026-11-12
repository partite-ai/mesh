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
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type InputQueries struct {
	*generatedInputQueries
}

func NewInputQueries(db modelg.DB) InputQueries {
	return InputQueries{&generatedInputQueries{db}}
}

type generatedInputQueries struct {
	db modelg.DB
}

func (q *generatedInputQueries) getDb() modelg.DB {
	return q.db
}

var _ inputQueries = (*generatedInputQueries)(nil)

func (q *generatedInputQueries) CreateInput(ctx context.Context, meshVersionID MeshVersionID, name string, agentVersionID AgentVersionID) (*Input, error) {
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

	sqlText__ += "INSERT INTO input ( "
	sqlText__ += "mesh_version_id, "
	sqlText__ += "name, "
	sqlText__ += "agent_version_id, "
	sqlText__ += "updated_at, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ Input

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.AgentVersionID, func(dst__ *int64) sql.Scanner {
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

				case "mesh_version_id":
					targets__[i__] = cvt__1

				case "agent_version_id":
					targets__[i__] = cvt__2

				case "name":
					targets__[i__] = &result__.Name

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedInputQueries) DeleteInput(ctx context.Context, id InputID) error {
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

	sqlText__ += "DELETE FROM input WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedInputQueries) FindInputsForMeshVersion(ctx context.Context, meshVersionID MeshVersionID) ([]*Input, error) {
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

	sqlText__ += "SELECT * FROM input WHERE mesh_version_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Input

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

		var result__ Input

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.EntityIDScanner(&result__.AgentVersionID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "mesh_version_id":
				targets__[i__] = cvt__1

			case "agent_version_id":
				targets__[i__] = cvt__2

			case "name":
				targets__[i__] = &result__.Name

			case "updated_at":
				targets__[i__] = &result__.UpdatedAt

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

func (q *generatedInputQueries) Get(ctx context.Context, ID InputID) (*Input, error) {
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

	sqlText__ += "SELECT * FROM input WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(ID))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ Input

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.AgentVersionID, func(dst__ *int64) sql.Scanner {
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

				case "mesh_version_id":
					targets__[i__] = cvt__1

				case "agent_version_id":
					targets__[i__] = cvt__2

				case "name":
					targets__[i__] = &result__.Name

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedInputQueries) UpdateInput(ctx context.Context, id InputID, params *InputUpdateParams) (*Input, error) {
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

	sqlText__ += "UPDATE input SET "
	sqlText__ += "updated_at = NOW() "
	if params.NewInputName.IsSet() {
		sqlText__ += ",name = "
		sqlText__ += vars__.CreatePlaceholder("new_input_name", converters.OptionalValuer(params.NewInputName, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.NewAgentVersionID.IsSet() {
		sqlText__ += ",agent_version_id = "
		sqlText__ += vars__.CreatePlaceholder("new_agent_version_id", converters.OptionalValuer(params.NewAgentVersionID, func(src__ AgentVersionID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Input

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.AgentVersionID, func(dst__ *int64) sql.Scanner {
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

				case "mesh_version_id":
					targets__[i__] = cvt__1

				case "agent_version_id":
					targets__[i__] = cvt__2

				case "name":
					targets__[i__] = &result__.Name

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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
