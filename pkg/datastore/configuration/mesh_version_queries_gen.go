// Generated source. DO NOT EDIT
package configuration

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/common"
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

type MeshVersionQueries struct {
	*generatedMeshVersionQueries
}

func NewMeshVersionQueries(db modelg.DB) MeshVersionQueries {
	return MeshVersionQueries{&generatedMeshVersionQueries{db}}
}

type generatedMeshVersionQueries struct {
	db modelg.DB
}

func (q *generatedMeshVersionQueries) getDb() modelg.DB {
	return q.db
}

var _ meshVersionQueries = (*generatedMeshVersionQueries)(nil)

func (q *generatedMeshVersionQueries) FindAllMeshVersions(ctx context.Context, meshID MeshID, page *common.OrderByDefaultPageParameters[int], query optional.Optional[string]) (common.PagedRowSet[MeshVersion, int], error) {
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

	sqlText__ += "SELECT *, lead(id) OVER (ORDER BY __cursor "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return page.Order.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last FROM ( "
	sqlText__ += "SELECT "
	sqlText__ += "*, "
	sqlText__ += "ordinal as __cursor "
	sqlText__ += "FROM "
	sqlText__ += "mesh_version "
	sqlText__ += "WHERE "
	sqlText__ += "mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += ") mv "
	func() {
		needPrefix__ := false
		wroteHead__ := false
		beforeWrite__ := func() {
			if !wroteHead__ {
				wroteHead__ = true
				sqlText__ += "WHERE "
			}
		}
		if page.Cursor.IsSet() {
			beforeWrite__()
			needPrefix__ = true
			sqlText__ += "__cursor "
			sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return page.Order.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "compare"})) + " "
			sqlText__ += vars__.CreatePlaceholder("cursor", converters.OptionalValuer(page.Cursor, func(src__ int) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
		}
		if query.IsSet() {
			beforeWrite__()
			if needPrefix__ {
				sqlText__ += "AND "
			}
			needPrefix__ = true
			sqlText__ += "id IN ( "
			sqlText__ += "SELECT rowid FROM mesh_version_search(partite_search_query( "
			sqlText__ += vars__.CreatePlaceholder("query", converters.OptionalValuer(query, func(src__ string) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
			sqlText__ += ") ) "
			sqlText__ += ") "
		}
	}()
	sqlText__ += "ORDER BY "
	sqlText__ += "__cursor "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return page.Order.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	if page.Limit.IsSet() {
		sqlText__ += "LIMIT "
		sqlText__ += vars__.CreatePlaceholder("limit", converters.OptionalValuer(page.Limit, func(src__ int) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*common.PagedRow[MeshVersion, int]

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

		var result__ common.PagedRow[MeshVersion, int]

		cvt__3 := converters.EntityIDScanner(&result__.Row.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.EntityIDScanner(&result__.Row.MeshID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.EntityIDScanner(&result__.Row.ModelSetID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.OptionalScanner(&result__.Row.Label, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__3

			case "mesh_id":
				targets__[i__] = cvt__4

			case "model_set_id":
				targets__[i__] = cvt__5

			case "is_draft":
				targets__[i__] = &result__.Row.IsDraft

			case "ordinal":
				targets__[i__] = &result__.Row.Ordinal

			case "label":
				targets__[i__] = cvt__8

			case "created_at":
				targets__[i__] = &result__.Row.CreatedAt

			case "updated_at":
				targets__[i__] = &result__.Row.UpdatedAt

			case "row":
				targets__[i__] = &result__.Row

			case "__cursor":
				targets__[i__] = &result__.Cursor

			case "__last":
				targets__[i__] = &result__.IsLast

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

func (q *generatedMeshVersionQueries) FindAllMeshVersionsCount(ctx context.Context, meshID MeshID, query optional.Optional[string]) (int, error) {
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
	sqlText__ += "COUNT(*) "
	sqlText__ += "FROM "
	sqlText__ += "mesh_version "
	sqlText__ += "WHERE "
	sqlText__ += "mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	if query.IsSet() {
		sqlText__ += "AND "
		sqlText__ += "id IN ( "
		sqlText__ += "SELECT rowid FROM mesh_version_search(partite_search_query( "
		sqlText__ += vars__.CreatePlaceholder("query", converters.OptionalValuer(query, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += ") ) "
		sqlText__ += ") "
	}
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

func (q *generatedMeshVersionQueries) FindDraftMeshVersionsUsingAgent(ctx context.Context, agentID AgentID) ([]*MeshVersion, error) {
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

	sqlText__ += "SELECT * FROM mesh_version mv "
	sqlText__ += "WHERE mv.is_draft AND ( "
	sqlText__ += "EXISTS ( "
	sqlText__ += "SELECT 1 FROM input "
	sqlText__ += "INNER JOIN agent_version av ON av.id = input.agent_version_id "
	sqlText__ += "WHERE input.mesh_version_id = mv.id AND av.agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(agentID))
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "OR EXISTS ( "
	sqlText__ += "SELECT 1 FROM link "
	sqlText__ += "INNER JOIN agent_version av ON av.id = link.from_agent_version_id OR av.id = link.to_agent_version_id "
	sqlText__ += "WHERE link.mesh_version_id = mv.id AND av.agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(agentID))
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += ") "
	sqlText__ += "ORDER BY mv.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*MeshVersion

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

		var result__ MeshVersion

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "mesh_id":
				targets__[i__] = cvt__1

			case "model_set_id":
				targets__[i__] = cvt__2

			case "is_draft":
				targets__[i__] = &result__.IsDraft

			case "ordinal":
				targets__[i__] = &result__.Ordinal

			case "label":
				targets__[i__] = cvt__5

			case "created_at":
				targets__[i__] = &result__.CreatedAt

			case "updated_at":
				targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) GetDraftMeshVersion(ctx context.Context, meshID MeshID) (*MeshVersion, error) {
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

	sqlText__ += "SELECT * FROM mesh_version WHERE mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += "AND is_draft = true; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) GetMeshVersion(ctx context.Context, id MeshVersionID) (*MeshVersion, error) {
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

	sqlText__ += "SELECT * FROM mesh_version WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) GetMeshVersionByLabel(ctx context.Context, meshID MeshID, label string) (*MeshVersion, error) {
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

	sqlText__ += "SELECT * FROM mesh_version WHERE mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += "AND label = "
	sqlText__ += vars__.CreatePlaceholder("label", label)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) GetMeshVersionByOrdinal(ctx context.Context, meshID MeshID, ordinal int) (*MeshVersion, error) {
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

	sqlText__ += "SELECT * FROM mesh_version WHERE mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += "AND ordinal = "
	sqlText__ += vars__.CreatePlaceholder("ordinal", ordinal)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) IsMeshVersion(ctx context.Context, meshID MeshID, meshVersionID MeshVersionID) (bool, error) {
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

	sqlText__ += "select exists ( "
	sqlText__ += "select "
	sqlText__ += "1 "
	sqlText__ += "from "
	sqlText__ += "mesh_version "
	sqlText__ += "where "
	sqlText__ += "mesh_version.mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += "and mesh_version.id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "
	sqlText__ += "); "

	var result__ bool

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

func (q *generatedMeshVersionQueries) UnlabelMeshVersion(ctx context.Context, meshVersionID MeshVersionID) (*MeshVersion, error) {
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

	sqlText__ += "UPDATE mesh_version "
	sqlText__ += "SET "
	sqlText__ += "label = NULL, "
	sqlText__ += "updated_at = CASE WHEN label IS NULL THEN updated_at ELSE NOW() END "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) UpdateModelSet(ctx context.Context, meshVersionID MeshVersionID, modelSetID ModelSetID) (*MeshVersion, error) {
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

	sqlText__ += "UPDATE mesh_version "
	sqlText__ += "SET "
	sqlText__ += "model_set_id = "
	sqlText__ += vars__.CreatePlaceholder("model_set_id", converters.EntityIDValuer(modelSetID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "
	sqlText__ += "AND is_draft = true "
	sqlText__ += "RETURNING *; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) copyInput(ctx context.Context, sourceInputID InputID, targetMeshVersionID MeshVersionID) (*Input, error) {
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
	sqlText__ += "input (mesh_version_id, agent_version_id, name, created_at, updated_at) "
	sqlText__ += "SELECT "
	sqlText__ += vars__.CreatePlaceholder("target_mesh_version_id", converters.EntityIDValuer(targetMeshVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "agent_version_id, "
	sqlText__ += "name, "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += "FROM "
	sqlText__ += "input "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("source_input_id", converters.EntityIDValuer(sourceInputID))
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

func (q *generatedMeshVersionQueries) copyInputResponses(ctx context.Context, sourceInputID InputID, targetInputID InputID) ([]*InputResponse, error) {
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
	sqlText__ += "input_response (input_id, name, description, message_type, created_at, updated_at) "
	sqlText__ += "SELECT "
	sqlText__ += vars__.CreatePlaceholder("target_input_id", converters.EntityIDValuer(targetInputID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "message_type, "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += "FROM "
	sqlText__ += "input_response "
	sqlText__ += "WHERE "
	sqlText__ += "input_id = "
	sqlText__ += vars__.CreatePlaceholder("source_input_id", converters.EntityIDValuer(sourceInputID))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*InputResponse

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

		var result__ InputResponse

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.InputID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.SerializableTypeScanner(&result__.MessageType)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "input_id":
				targets__[i__] = cvt__1

			case "name":
				targets__[i__] = &result__.Name

			case "description":
				targets__[i__] = &result__.Description

			case "message_type":
				targets__[i__] = cvt__4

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

func (q *generatedMeshVersionQueries) copyLink(ctx context.Context, sourceLinkID LinkID, targetMeshVersionID MeshVersionID) (*Link, error) {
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
	sqlText__ += "link (stable_id, mesh_version_id, from_agent_version_id, to_agent_version_id, name, description, transfers_control, updated_at, created_at) "
	sqlText__ += "SELECT "
	sqlText__ += "stable_id, "
	sqlText__ += vars__.CreatePlaceholder("target_mesh_version_id", converters.EntityIDValuer(targetMeshVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "from_agent_version_id, "
	sqlText__ += "to_agent_version_id, "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "transfers_control, "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += "FROM "
	sqlText__ += "link "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("source_link_id", converters.EntityIDValuer(sourceLinkID))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Link

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.EntityIDScanner(&result__.FromAgentVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.EntityIDScanner(&result__.ToAgentVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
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

				case "stable_id":
					targets__[i__] = &result__.StableID

				case "mesh_version_id":
					targets__[i__] = cvt__2

				case "from_agent_version_id":
					targets__[i__] = cvt__3

				case "to_agent_version_id":
					targets__[i__] = cvt__4

				case "name":
					targets__[i__] = &result__.Name

				case "description":
					targets__[i__] = cvt__6

				case "transfers_control":
					targets__[i__] = &result__.TransfersControl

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

func (q *generatedMeshVersionQueries) copyLinkResponses(ctx context.Context, sourceLinkID LinkID, targetLinkID LinkID) ([]*LinkResponse, error) {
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
	sqlText__ += "link_response (link_id, name, description, message_type, created_at, updated_at) "
	sqlText__ += "SELECT "
	sqlText__ += vars__.CreatePlaceholder("target_link_id", converters.EntityIDValuer(targetLinkID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "message_type, "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += "FROM link_response "
	sqlText__ += "WHERE link_id = "
	sqlText__ += vars__.CreatePlaceholder("source_link_id", converters.EntityIDValuer(sourceLinkID))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*LinkResponse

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

		var result__ LinkResponse

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.LinkID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.SerializableTypeScanner(&result__.MessageType)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "link_id":
				targets__[i__] = cvt__1

			case "name":
				targets__[i__] = &result__.Name

			case "description":
				targets__[i__] = &result__.Description

			case "message_type":
				targets__[i__] = cvt__4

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

func (q *generatedMeshVersionQueries) createMeshVersion(ctx context.Context, meshID MeshID, modelSetID ModelSetID, isDraft bool) (*MeshVersion, error) {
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
	sqlText__ += "mesh_version (mesh_id, model_set_id, ordinal, is_draft, created_at, updated_at) "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("model_set_id", converters.EntityIDValuer(modelSetID))
	sqlText__ += " "
	sqlText__ += ", (SELECT COALESCE(MAX(ordinal)+1, 1) FROM mesh_version WHERE mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += ") , "
	sqlText__ += vars__.CreatePlaceholder("is_draft", isDraft)
	sqlText__ += " "
	sqlText__ += ", NOW(), NOW()) "
	sqlText__ += "RETURNING *; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) deleteMeshVersion(ctx context.Context, meshVersionID MeshVersionID) error {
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

	sqlText__ += "DELETE FROM "
	sqlText__ += "mesh_version "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMeshVersionQueries) findMeshInputs(ctx context.Context, meshVersionID MeshVersionID) ([]*Input, error) {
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
	sqlText__ += "input "
	sqlText__ += "WHERE "
	sqlText__ += "mesh_version_id = "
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

func (q *generatedMeshVersionQueries) findMeshLinks(ctx context.Context, meshVersionID MeshVersionID) ([]*Link, error) {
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
	sqlText__ += "link "
	sqlText__ += "WHERE "
	sqlText__ += "mesh_version_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Link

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

		var result__ Link

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.EntityIDScanner(&result__.MeshVersionID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.EntityIDScanner(&result__.FromAgentVersionID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.EntityIDScanner(&result__.ToAgentVersionID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "stable_id":
				targets__[i__] = &result__.StableID

			case "mesh_version_id":
				targets__[i__] = cvt__2

			case "from_agent_version_id":
				targets__[i__] = cvt__3

			case "to_agent_version_id":
				targets__[i__] = cvt__4

			case "name":
				targets__[i__] = &result__.Name

			case "description":
				targets__[i__] = cvt__6

			case "transfers_control":
				targets__[i__] = &result__.TransfersControl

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

func (q *generatedMeshVersionQueries) labelDraftMeshVersion(ctx context.Context, meshID MeshID, label string) (*MeshVersion, error) {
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

	sqlText__ += "UPDATE mesh_version "
	sqlText__ += "SET "
	sqlText__ += "label = "
	sqlText__ += vars__.CreatePlaceholder("label", label)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE "
	sqlText__ += "mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += "AND is_draft = true "
	sqlText__ += "RETURNING *; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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

func (q *generatedMeshVersionQueries) labelMeshVersion(ctx context.Context, meshVersionID MeshVersionID, label string) (*MeshVersion, error) {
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

	sqlText__ += "UPDATE mesh_version "
	sqlText__ += "SET "
	sqlText__ += "label = "
	sqlText__ += vars__.CreatePlaceholder("label", label)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ MeshVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MeshID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = cvt__1

				case "model_set_id":
					targets__[i__] = cvt__2

				case "is_draft":
					targets__[i__] = &result__.IsDraft

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__5

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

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
