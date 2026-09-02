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

type InstalledParticleQueries struct {
	*generatedInstalledParticleQueries
}

func NewInstalledParticleQueries(db modelg.DB) InstalledParticleQueries {
	return InstalledParticleQueries{&generatedInstalledParticleQueries{db}}
}

type generatedInstalledParticleQueries struct {
	db modelg.DB
}

func (q *generatedInstalledParticleQueries) getDb() modelg.DB {
	return q.db
}

var _ installedParticleQueries = (*generatedInstalledParticleQueries)(nil)

func (q *generatedInstalledParticleQueries) CreateInstalledParticle(ctx context.Context, params *InstalledParticleCreateParams) (*InstalledParticle, error) {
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

	sqlText__ += "INSERT INTO installed_particle ( "
	sqlText__ += "name, "
	sqlText__ += "active_artifact_id, "
	sqlText__ += "accepted_capabilities_json, "
	sqlText__ += "kv_workspace_id, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("active_artifact_id", converters.EntityIDValuer(params.ActiveArtifactID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("accepted_capabilities_json", params.AcceptedCapabilitiesJSON)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("kv_workspace_id", converters.OptionalValuer(params.KvWorkspaceID, func(src__ WorkspaceID) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING id, name, active_artifact_id, accepted_capabilities_json, kv_workspace_id, created_at, updated_at; "

	var result__ InstalledParticle

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ActiveArtifactID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.KvWorkspaceID, func(dst__ *WorkspaceID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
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

				case "name":
					targets__[i__] = &result__.Name

				case "active_artifact_id":
					targets__[i__] = cvt__2

				case "accepted_capabilities_json":
					targets__[i__] = &result__.AcceptedCapabilitiesJSON

				case "kv_workspace_id":
					targets__[i__] = cvt__4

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

func (q *generatedInstalledParticleQueries) DeleteInstalledParticle(ctx context.Context, id InstalledParticleID) error {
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

	sqlText__ += "DELETE FROM installed_particle WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedInstalledParticleQueries) FindAllInstalledParticles(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[InstalledParticle, string], error) {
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
	sqlText__ += "id, "
	sqlText__ += "name, "
	sqlText__ += "active_artifact_id, "
	sqlText__ += "accepted_capabilities_json, "
	sqlText__ += "kv_workspace_id, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at, "
	sqlText__ += collectErr__(converters.OptionalTexter(page.OrderBy, func(src__ SortColumn) modelg.SQLTexter {
		return modelg.SQLTexterForSimpleModeSQLTexter(src__)
	}).SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AS __cursor, "
	sqlText__ += "lead(id) OVER (ORDER BY "
	sqlText__ += collectErr__(converters.OptionalTexter(page.OrderBy, func(src__ SortColumn) modelg.SQLTexter {
		return modelg.SQLTexterForSimpleModeSQLTexter(src__)
	}).SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return page.Order.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM "
	sqlText__ += "installed_particle "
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
			sqlText__ += collectErr__(converters.OptionalTexter(page.OrderBy, func(src__ SortColumn) modelg.SQLTexter {
				return modelg.SQLTexterForSimpleModeSQLTexter(src__)
			}).SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
			sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return page.Order.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "compare"})) + " "
			sqlText__ += vars__.CreatePlaceholder("cursor", converters.OptionalValuer(page.Cursor, func(src__ string) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
		}
		if page.Query.IsSet() {
			beforeWrite__()
			if needPrefix__ {
				sqlText__ += "AND "
			}
			needPrefix__ = true
			sqlText__ += "id IN ( "
			sqlText__ += "SELECT rowid FROM installed_particle_search(partite_search_query( "
			sqlText__ += vars__.CreatePlaceholder("query", converters.OptionalValuer(page.Query, func(src__ string) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
			sqlText__ += ") ) "
			sqlText__ += ") "
		}
	}()
	sqlText__ += "ORDER BY "
	sqlText__ += collectErr__(converters.OptionalTexter(page.OrderBy, func(src__ SortColumn) modelg.SQLTexter {
		return modelg.SQLTexterForSimpleModeSQLTexter(src__)
	}).SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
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

	var allRows__ []*common.PagedRow[InstalledParticle, string]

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

		var result__ common.PagedRow[InstalledParticle, string]

		cvt__3 := converters.EntityIDScanner(&result__.Row.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.EntityIDScanner(&result__.Row.ActiveArtifactID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.OptionalScanner(&result__.Row.KvWorkspaceID, func(dst__ *WorkspaceID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__3

			case "name":
				targets__[i__] = &result__.Row.Name

			case "active_artifact_id":
				targets__[i__] = cvt__5

			case "accepted_capabilities_json":
				targets__[i__] = &result__.Row.AcceptedCapabilitiesJSON

			case "kv_workspace_id":
				targets__[i__] = cvt__7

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

func (q *generatedInstalledParticleQueries) FindAllInstalledParticlesCount(ctx context.Context, query optional.Optional[string]) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM installed_particle "
	if query.IsSet() {
		sqlText__ += "WHERE "
		sqlText__ += "id IN ( "
		sqlText__ += "SELECT rowid FROM installed_particle_search(partite_search_query( "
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

func (q *generatedInstalledParticleQueries) GetInstalledParticle(ctx context.Context, id InstalledParticleID) (*InstalledParticle, error) {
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

	sqlText__ += "SELECT id, name, active_artifact_id, accepted_capabilities_json, kv_workspace_id, created_at, updated_at "
	sqlText__ += "FROM installed_particle "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ InstalledParticle

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ActiveArtifactID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.KvWorkspaceID, func(dst__ *WorkspaceID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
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

				case "name":
					targets__[i__] = &result__.Name

				case "active_artifact_id":
					targets__[i__] = cvt__2

				case "accepted_capabilities_json":
					targets__[i__] = &result__.AcceptedCapabilitiesJSON

				case "kv_workspace_id":
					targets__[i__] = cvt__4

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

func (q *generatedInstalledParticleQueries) GetInstalledParticleAgentCount(ctx context.Context, installedParticleID InstalledParticleID) (int, error) {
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

	sqlText__ += "SELECT COUNT(DISTINCT agent.id) "
	sqlText__ += "FROM particle_agent_association "
	sqlText__ += "INNER JOIN agent_version ON particle_agent_association.agent_version_id = agent_version.id "
	sqlText__ += "INNER JOIN agent ON agent_version.agent_id = agent.id "
	sqlText__ += "WHERE installed_particle_id = "
	sqlText__ += vars__.CreatePlaceholder("installed_particle_id", converters.EntityIDValuer(installedParticleID))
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

func (q *generatedInstalledParticleQueries) GetInstalledParticleByName(ctx context.Context, name string) (*InstalledParticle, error) {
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

	sqlText__ += "SELECT id, name, active_artifact_id, accepted_capabilities_json, kv_workspace_id, created_at, updated_at "
	sqlText__ += "FROM installed_particle "
	sqlText__ += "WHERE name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ InstalledParticle

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ActiveArtifactID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.KvWorkspaceID, func(dst__ *WorkspaceID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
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

				case "name":
					targets__[i__] = &result__.Name

				case "active_artifact_id":
					targets__[i__] = cvt__2

				case "accepted_capabilities_json":
					targets__[i__] = &result__.AcceptedCapabilitiesJSON

				case "kv_workspace_id":
					targets__[i__] = cvt__4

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

func (q *generatedInstalledParticleQueries) UpdateInstalledParticle(ctx context.Context, id InstalledParticleID, params *InstalledParticleUpdateParams) (*InstalledParticle, error) {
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

	sqlText__ += "UPDATE installed_particle "
	sqlText__ += "SET updated_at = NOW() "
	if params.Name.IsSet() {
		sqlText__ += ", name = "
		sqlText__ += vars__.CreatePlaceholder("name", converters.OptionalValuer(params.Name, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ActiveArtifactID.IsSet() {
		sqlText__ += ", active_artifact_id = "
		sqlText__ += vars__.CreatePlaceholder("active_artifact_id", converters.OptionalValuer(params.ActiveArtifactID, func(src__ ParticleArtifactID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	if params.AcceptedCapabilitiesJSON.IsSet() {
		sqlText__ += ", accepted_capabilities_json = "
		sqlText__ += vars__.CreatePlaceholder("accepted_capabilities_json", converters.OptionalValuer(params.AcceptedCapabilitiesJSON, func(src__ []byte) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.KvWorkspaceID.IsSet() {
		sqlText__ += ", kv_workspace_id = "
		sqlText__ += vars__.CreatePlaceholder("kv_workspace_id", converters.OptionalValuer(params.KvWorkspaceID, func(src__ WorkspaceID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ InstalledParticle

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ActiveArtifactID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.KvWorkspaceID, func(dst__ *WorkspaceID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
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

				case "name":
					targets__[i__] = &result__.Name

				case "active_artifact_id":
					targets__[i__] = cvt__2

				case "accepted_capabilities_json":
					targets__[i__] = &result__.AcceptedCapabilitiesJSON

				case "kv_workspace_id":
					targets__[i__] = cvt__4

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
