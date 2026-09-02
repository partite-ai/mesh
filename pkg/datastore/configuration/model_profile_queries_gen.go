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

type ModelProfileQueries struct {
	*generatedModelProfileQueries
}

func NewModelProfileQueries(db modelg.DB) ModelProfileQueries {
	return ModelProfileQueries{&generatedModelProfileQueries{db}}
}

type generatedModelProfileQueries struct {
	db modelg.DB
}

func (q *generatedModelProfileQueries) getDb() modelg.DB {
	return q.db
}

var _ modelProfileQueries = (*generatedModelProfileQueries)(nil)

func (q *generatedModelProfileQueries) CreateModelProfile(ctx context.Context, params *ModelProfileCreateParams) (*ModelProfile, error) {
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

	sqlText__ += "WITH provider AS MATERIALIZED ( "
	sqlText__ += "SELECT "
	sqlText__ += "provider_type, "
	sqlText__ += "provider_config, "
	sqlText__ += "name "
	sqlText__ += "FROM model_provider m "
	sqlText__ += "WHERE m.id = "
	sqlText__ += vars__.CreatePlaceholder("provider_id", converters.EntityIDValuer(params.ProviderID))
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "INSERT INTO model_profile ( "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "provider_id, "
	sqlText__ += "profile_config, "
	sqlText__ += "tags, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", converters.OptionalValuer(params.Description, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("provider_id", converters.EntityIDValuer(params.ProviderID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("profile_config", converters.JSONValuer(params.ProfileConfig))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tags", converters.JSONValuer(params.Tags))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING "
	sqlText__ += "*, "
	sqlText__ += "(SELECT provider_type FROM provider) AS provider_type, "
	sqlText__ += "(SELECT provider_config FROM provider) AS provider_config, "
	sqlText__ += "(SELECT name FROM provider) AS provider_name "
	sqlText__ += "; "

	var result__ ModelProfile

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.EntityIDScanner(&result__.ProviderID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.JSONScanner(&result__.ProviderConfig)

	cvt__7 := converters.JSONScanner(&result__.ProfileConfig)

	cvt__8 := converters.JSONScanner(&result__.Tags)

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

				case "description":
					targets__[i__] = cvt__2

				case "provider_id":
					targets__[i__] = cvt__3

				case "provider_name":
					targets__[i__] = &result__.ProviderName

				case "provider_type":
					targets__[i__] = &result__.ProviderType

				case "provider_config":
					targets__[i__] = cvt__6

				case "profile_config":
					targets__[i__] = cvt__7

				case "tags":
					targets__[i__] = cvt__8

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

func (q *generatedModelProfileQueries) DeleteModelProfile(ctx context.Context, id ModelProfileID) error {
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

	sqlText__ += "DELETE FROM model_profile "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedModelProfileQueries) FindAllModelProfileSummaries(ctx context.Context, params *common.OrderByPageSearchParameters[string, ModelProfileSortColumn]) (common.PagedRowSet[ModelProfileSummary, string], error) {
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
	sqlText__ += "mp.id AS id, "
	sqlText__ += "mp.name AS name, "
	sqlText__ += "mp.description AS description, "
	sqlText__ += "m.provider_type AS provider_type, "
	sqlText__ += "m.name AS provider_name, "
	sqlText__ += collectErr__(converters.OptionalTexter(params.OrderBy, func(src__ ModelProfileSortColumn) modelg.SQLTexter {
		return modelg.SQLTexterForSimpleModeSQLTexter(src__)
	}).SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "AS __cursor, "
	sqlText__ += "lead(mp.id) OVER (ORDER BY "
	sqlText__ += collectErr__(converters.OptionalTexter(params.OrderBy, func(src__ ModelProfileSortColumn) modelg.SQLTexter {
		return modelg.SQLTexterForSimpleModeSQLTexter(src__)
	}).SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return params.Order.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") IS NULL AS __last "
	sqlText__ += "FROM "
	sqlText__ += "model_profile mp "
	sqlText__ += "INNER JOIN model_provider m ON mp.provider_id = m.id "
	func() {
		needPrefix__ := false
		wroteHead__ := false
		beforeWrite__ := func() {
			if !wroteHead__ {
				wroteHead__ = true
				sqlText__ += "WHERE "
			}
		}
		if params.Cursor.IsSet() {
			beforeWrite__()
			needPrefix__ = true
			sqlText__ += collectErr__(converters.OptionalTexter(params.OrderBy, func(src__ ModelProfileSortColumn) modelg.SQLTexter {
				return modelg.SQLTexterForSimpleModeSQLTexter(src__)
			}).SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
			sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return params.Order.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: "compare"})) + " "
			sqlText__ += vars__.CreatePlaceholder("cursor", converters.OptionalValuer(params.Cursor, func(src__ string) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
		}
		if params.Query.IsSet() {
			beforeWrite__()
			if needPrefix__ {
				sqlText__ += "AND "
			}
			needPrefix__ = true
			sqlText__ += "mp.id IN ( "
			sqlText__ += "SELECT rowid FROM model_profile_search(partite_search_query( "
			sqlText__ += vars__.CreatePlaceholder("query", converters.OptionalValuer(params.Query, func(src__ string) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
			sqlText__ += ") ) "
			sqlText__ += ") "
		}
	}()
	sqlText__ += "ORDER BY "
	sqlText__ += collectErr__(converters.OptionalTexter(params.OrderBy, func(src__ ModelProfileSortColumn) modelg.SQLTexter {
		return modelg.SQLTexterForSimpleModeSQLTexter(src__)
	}).SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return params.Order.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	if params.Limit.IsSet() {
		sqlText__ += "LIMIT "
		sqlText__ += vars__.CreatePlaceholder("limit", converters.OptionalValuer(params.Limit, func(src__ int) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*common.PagedRow[ModelProfileSummary, string]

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

		var result__ common.PagedRow[ModelProfileSummary, string]

		cvt__3 := converters.EntityIDScanner(&result__.Row.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.Row.Description, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__3

			case "name":
				targets__[i__] = &result__.Row.Name

			case "description":
				targets__[i__] = cvt__5

			case "provider_name":
				targets__[i__] = &result__.Row.ProviderName

			case "provider_type":
				targets__[i__] = &result__.Row.ProviderType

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

func (q *generatedModelProfileQueries) FindAllModelProfileSummariesCount(ctx context.Context, query optional.Optional[string]) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM model_profile "
	if query.IsSet() {
		sqlText__ += "WHERE "
		sqlText__ += "id IN ( "
		sqlText__ += "SELECT rowid FROM model_profile_search(partite_search_query( "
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

func (q *generatedModelProfileQueries) GetModelProfile(ctx context.Context, id ModelProfileID) (*ModelProfile, error) {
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
	sqlText__ += "mp.*, "
	sqlText__ += "m.provider_type AS provider_type, "
	sqlText__ += "m.provider_config AS provider_config, "
	sqlText__ += "m.name AS provider_name "
	sqlText__ += "FROM model_profile mp "
	sqlText__ += "INNER JOIN model_provider m ON mp.provider_id = m.id "
	sqlText__ += "WHERE mp.id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ ModelProfile

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.EntityIDScanner(&result__.ProviderID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.JSONScanner(&result__.ProviderConfig)

	cvt__7 := converters.JSONScanner(&result__.ProfileConfig)

	cvt__8 := converters.JSONScanner(&result__.Tags)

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

				case "description":
					targets__[i__] = cvt__2

				case "provider_id":
					targets__[i__] = cvt__3

				case "provider_name":
					targets__[i__] = &result__.ProviderName

				case "provider_type":
					targets__[i__] = &result__.ProviderType

				case "provider_config":
					targets__[i__] = cvt__6

				case "profile_config":
					targets__[i__] = cvt__7

				case "tags":
					targets__[i__] = cvt__8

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

func (q *generatedModelProfileQueries) GetModelProfileByProviderAndName(ctx context.Context, providerID ModelProviderID, name string) (*ModelProfile, error) {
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
	sqlText__ += "mp.*, "
	sqlText__ += "m.provider_type AS provider_type, "
	sqlText__ += "m.provider_config AS provider_config, "
	sqlText__ += "m.name AS provider_name "
	sqlText__ += "FROM model_profile mp "
	sqlText__ += "INNER JOIN model_provider m ON mp.provider_id = m.id "
	sqlText__ += "WHERE mp.provider_id = "
	sqlText__ += vars__.CreatePlaceholder("provider_id", converters.EntityIDValuer(providerID))
	sqlText__ += " "
	sqlText__ += "AND mp.name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ ModelProfile

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.EntityIDScanner(&result__.ProviderID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.JSONScanner(&result__.ProviderConfig)

	cvt__7 := converters.JSONScanner(&result__.ProfileConfig)

	cvt__8 := converters.JSONScanner(&result__.Tags)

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

				case "description":
					targets__[i__] = cvt__2

				case "provider_id":
					targets__[i__] = cvt__3

				case "provider_name":
					targets__[i__] = &result__.ProviderName

				case "provider_type":
					targets__[i__] = &result__.ProviderType

				case "provider_config":
					targets__[i__] = cvt__6

				case "profile_config":
					targets__[i__] = cvt__7

				case "tags":
					targets__[i__] = cvt__8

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

func (q *generatedModelProfileQueries) GetModelProfilesByProvider(ctx context.Context, providerID ModelProviderID) ([]*ModelProfile, error) {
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
	sqlText__ += "mp.*, "
	sqlText__ += "m.provider_type AS provider_type, "
	sqlText__ += "m.provider_config AS provider_config, "
	sqlText__ += "m.name AS provider_name "
	sqlText__ += "FROM model_profile mp "
	sqlText__ += "INNER JOIN model_provider m ON mp.provider_id = m.id "
	sqlText__ += "WHERE mp.provider_id = "
	sqlText__ += vars__.CreatePlaceholder("provider_id", converters.EntityIDValuer(providerID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ModelProfile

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

		var result__ ModelProfile

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.EntityIDScanner(&result__.ProviderID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.JSONScanner(&result__.ProviderConfig)

		cvt__7 := converters.JSONScanner(&result__.ProfileConfig)

		cvt__8 := converters.JSONScanner(&result__.Tags)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "name":
				targets__[i__] = &result__.Name

			case "description":
				targets__[i__] = cvt__2

			case "provider_id":
				targets__[i__] = cvt__3

			case "provider_name":
				targets__[i__] = &result__.ProviderName

			case "provider_type":
				targets__[i__] = &result__.ProviderType

			case "provider_config":
				targets__[i__] = cvt__6

			case "profile_config":
				targets__[i__] = cvt__7

			case "tags":
				targets__[i__] = cvt__8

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

func (q *generatedModelProfileQueries) UpdateModelProfile(ctx context.Context, id ModelProfileID, params *ModelProfileUpdateParams) (*ModelProfile, error) {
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

	sqlText__ += "WITH provider AS MATERIALIZED ( "
	sqlText__ += "SELECT "
	sqlText__ += "provider_type, "
	sqlText__ += "provider_config, "
	sqlText__ += "m.name as name "
	sqlText__ += "FROM model_provider m "
	sqlText__ += "INNER JOIN model_profile mp ON mp.provider_id = m.id "
	sqlText__ += "WHERE mp.id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "UPDATE model_profile "
	sqlText__ += "SET "
	sqlText__ += "updated_at = NOW() "
	if params.Name.IsSet() {
		sqlText__ += ", name = "
		sqlText__ += vars__.CreatePlaceholder("name", converters.OptionalValuer(params.Name, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.Description.IsSet() {
		sqlText__ += ", description = "
		sqlText__ += vars__.CreatePlaceholder("description", converters.OptionalValuer(params.Description, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ProfileConfig.IsSet() {
		sqlText__ += ", profile_config = "
		sqlText__ += vars__.CreatePlaceholder("profile_config", converters.JSONValuer(params.ProfileConfig))
		sqlText__ += " "
	}
	if params.Tags.IsSet() {
		sqlText__ += ", tags = "
		sqlText__ += vars__.CreatePlaceholder("tags", converters.JSONValuer(params.Tags))
		sqlText__ += " "
	}
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING "
	sqlText__ += "*, "
	sqlText__ += "(SELECT provider_type FROM provider) AS provider_type, "
	sqlText__ += "(SELECT provider_config FROM provider) AS provider_config, "
	sqlText__ += "(SELECT name FROM provider) AS provider_name "
	sqlText__ += "; "

	var result__ ModelProfile

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.EntityIDScanner(&result__.ProviderID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.JSONScanner(&result__.ProviderConfig)

	cvt__7 := converters.JSONScanner(&result__.ProfileConfig)

	cvt__8 := converters.JSONScanner(&result__.Tags)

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

				case "description":
					targets__[i__] = cvt__2

				case "provider_id":
					targets__[i__] = cvt__3

				case "provider_name":
					targets__[i__] = &result__.ProviderName

				case "provider_type":
					targets__[i__] = &result__.ProviderType

				case "provider_config":
					targets__[i__] = cvt__6

				case "profile_config":
					targets__[i__] = cvt__7

				case "tags":
					targets__[i__] = cvt__8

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
