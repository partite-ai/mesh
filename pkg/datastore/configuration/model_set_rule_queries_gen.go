// Generated source. DO NOT EDIT
package configuration

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type ModelSetRuleQueries struct {
	*generatedModelSetRuleQueries
}

func NewModelSetRuleQueries(db modelg.DB) ModelSetRuleQueries {
	return ModelSetRuleQueries{&generatedModelSetRuleQueries{db}}
}

type generatedModelSetRuleQueries struct {
	db modelg.DB
}

func (q *generatedModelSetRuleQueries) getDb() modelg.DB {
	return q.db
}

var _ modelSetRuleQueries = (*generatedModelSetRuleQueries)(nil)

func (q *generatedModelSetRuleQueries) CreateModelSetRule(ctx context.Context, params *ModelSetRuleCreateParams) (*ModelSetRule, error) {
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

	sqlText__ += "INSERT INTO model_set_rule ( "
	sqlText__ += "model_set_id, "
	sqlText__ += "model_profile_id, "
	sqlText__ += "\"order\" , "
	sqlText__ += "complexity, "
	sqlText__ += "match_tags "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("model_set_id", converters.EntityIDValuer(params.ModelSetID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("model_profile_id", converters.EntityIDValuer(params.ModelProfileID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("order", params.Order)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("complexity", converters.OptionalValuer(params.Complexity, func(src__ model.Complexity) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("match_tags", converters.JSONValuer(params.MatchTags))
	sqlText__ += " "
	sqlText__ += ") RETURNING *; "

	var result__ ModelSetRule

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.OptionalScanner(&result__.Complexity, func(dst__ *model.Complexity) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.MatchTags)

	cvt__5 := converters.EntityIDScanner(&result__.ModelProfileID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.EntityIDScanner(&result__.ModelProviderID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.JSONScanner(&result__.ModelProviderConfig)

	cvt__11 := converters.JSONScanner(&result__.ModelProfileConfig)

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

				case "model_set_id":
					targets__[i__] = cvt__1

				case "order":
					targets__[i__] = &result__.Order

				case "complexity":
					targets__[i__] = cvt__3

				case "match_tags":
					targets__[i__] = cvt__4

				case "model_profile_id":
					targets__[i__] = cvt__5

				case "model_provider_type":
					targets__[i__] = &result__.ModelProviderType

				case "model_provider_id":
					targets__[i__] = cvt__7

				case "model_provider_name":
					targets__[i__] = &result__.ModelProviderName

				case "model_provider_config":
					targets__[i__] = cvt__9

				case "model_profile_name":
					targets__[i__] = &result__.ModelProfileName

				case "model_profile_config":
					targets__[i__] = cvt__11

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

func (q *generatedModelSetRuleQueries) DeleteModelSetRule(ctx context.Context, id ModelSetRuleID) error {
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

	sqlText__ += "DELETE FROM model_set_rule "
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

func (q *generatedModelSetRuleQueries) DeleteModelSetRulesByModelSet(ctx context.Context, modelSetID ModelSetID) error {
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

	sqlText__ += "DELETE FROM model_set_rule "
	sqlText__ += "WHERE model_set_id = "
	sqlText__ += vars__.CreatePlaceholder("model_set_id", converters.EntityIDValuer(modelSetID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedModelSetRuleQueries) GetAllModelSetRulesByModelSet(ctx context.Context, modelSetID ModelSetID) ([]*ModelSetRule, error) {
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
	sqlText__ += "msr.id, "
	sqlText__ += "msr. \"order\" , "
	sqlText__ += "msr.model_set_id, "
	sqlText__ += "msr.model_profile_id, "
	sqlText__ += "msr.complexity, "
	sqlText__ += "msr.match_tags, "
	sqlText__ += "m.provider_type AS model_provider_type, "
	sqlText__ += "m.name AS model_provider_name, "
	sqlText__ += "m.id AS model_provider_id, "
	sqlText__ += "m.provider_config AS model_provider_config, "
	sqlText__ += "mp.name AS model_profile_name, "
	sqlText__ += "mp.profile_config AS model_profile_config "
	sqlText__ += "FROM "
	sqlText__ += "model_set_rule msr "
	sqlText__ += "INNER JOIN model_profile mp ON msr.model_profile_id = mp.id "
	sqlText__ += "INNER JOIN model_provider m ON mp.provider_id = m.id "
	sqlText__ += "WHERE "
	sqlText__ += "msr.model_set_id = "
	sqlText__ += vars__.CreatePlaceholder("model_set_id", converters.EntityIDValuer(modelSetID))
	sqlText__ += " "
	sqlText__ += "UNION ALL "
	sqlText__ += "SELECT "
	sqlText__ += "-1 AS id, "
	sqlText__ += "1000000000 AS \"order\" , "
	sqlText__ += vars__.CreatePlaceholder("model_set_id", converters.EntityIDValuer(modelSetID))
	sqlText__ += " "
	sqlText__ += "AS model_set_id, "
	sqlText__ += "ms.default_model_profile_id AS model_profile_id, "
	sqlText__ += "NULL AS complexity, "
	sqlText__ += "NULL AS match_tags, "
	sqlText__ += "m.provider_type AS model_provider_type, "
	sqlText__ += "m.name AS model_provider_name, "
	sqlText__ += "m.id AS model_provider_id, "
	sqlText__ += "m.provider_config AS model_provider_config, "
	sqlText__ += "mp.name AS model_profile_name, "
	sqlText__ += "mp.profile_config AS model_profile_config "
	sqlText__ += "FROM "
	sqlText__ += "model_set ms "
	sqlText__ += "INNER JOIN model_profile mp ON ms.default_model_profile_id = mp.id "
	sqlText__ += "INNER JOIN model_provider m ON mp.provider_id = m.id "
	sqlText__ += "WHERE "
	sqlText__ += "ms.id = "
	sqlText__ += vars__.CreatePlaceholder("model_set_id", converters.EntityIDValuer(modelSetID))
	sqlText__ += " "
	sqlText__ += "ORDER BY "
	sqlText__ += "\"order\" ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ModelSetRule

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

		var result__ ModelSetRule

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.OptionalScanner(&result__.Complexity, func(dst__ *model.Complexity) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.JSONScanner(&result__.MatchTags)

		cvt__5 := converters.EntityIDScanner(&result__.ModelProfileID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.EntityIDScanner(&result__.ModelProviderID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.JSONScanner(&result__.ModelProviderConfig)

		cvt__11 := converters.JSONScanner(&result__.ModelProfileConfig)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "model_set_id":
				targets__[i__] = cvt__1

			case "order":
				targets__[i__] = &result__.Order

			case "complexity":
				targets__[i__] = cvt__3

			case "match_tags":
				targets__[i__] = cvt__4

			case "model_profile_id":
				targets__[i__] = cvt__5

			case "model_provider_type":
				targets__[i__] = &result__.ModelProviderType

			case "model_provider_id":
				targets__[i__] = cvt__7

			case "model_provider_name":
				targets__[i__] = &result__.ModelProviderName

			case "model_provider_config":
				targets__[i__] = cvt__9

			case "model_profile_name":
				targets__[i__] = &result__.ModelProfileName

			case "model_profile_config":
				targets__[i__] = cvt__11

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

func (q *generatedModelSetRuleQueries) GetEditableModelSetRulesByModelSet(ctx context.Context, modelSetID ModelSetID) ([]*ModelSetRule, error) {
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
	sqlText__ += "msr.*, "
	sqlText__ += "m.provider_type AS model_provider_type, "
	sqlText__ += "m.id AS model_provider_id, "
	sqlText__ += "m.name AS model_provider_name, "
	sqlText__ += "m.provider_config AS model_provider_config, "
	sqlText__ += "mp.name AS model_profile_name, "
	sqlText__ += "mp.profile_config AS model_profile_config "
	sqlText__ += "FROM "
	sqlText__ += "model_set_rule msr "
	sqlText__ += "INNER JOIN model_profile mp ON msr.model_profile_id = mp.id "
	sqlText__ += "INNER JOIN model_provider m ON mp.provider_id = m.id "
	sqlText__ += "WHERE "
	sqlText__ += "msr.model_set_id = "
	sqlText__ += vars__.CreatePlaceholder("model_set_id", converters.EntityIDValuer(modelSetID))
	sqlText__ += " "
	sqlText__ += "ORDER BY "
	sqlText__ += "\"order\" ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ModelSetRule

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

		var result__ ModelSetRule

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.OptionalScanner(&result__.Complexity, func(dst__ *model.Complexity) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.JSONScanner(&result__.MatchTags)

		cvt__5 := converters.EntityIDScanner(&result__.ModelProfileID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.EntityIDScanner(&result__.ModelProviderID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.JSONScanner(&result__.ModelProviderConfig)

		cvt__11 := converters.JSONScanner(&result__.ModelProfileConfig)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "model_set_id":
				targets__[i__] = cvt__1

			case "order":
				targets__[i__] = &result__.Order

			case "complexity":
				targets__[i__] = cvt__3

			case "match_tags":
				targets__[i__] = cvt__4

			case "model_profile_id":
				targets__[i__] = cvt__5

			case "model_provider_type":
				targets__[i__] = &result__.ModelProviderType

			case "model_provider_id":
				targets__[i__] = cvt__7

			case "model_provider_name":
				targets__[i__] = &result__.ModelProviderName

			case "model_provider_config":
				targets__[i__] = cvt__9

			case "model_profile_name":
				targets__[i__] = &result__.ModelProfileName

			case "model_profile_config":
				targets__[i__] = cvt__11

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

func (q *generatedModelSetRuleQueries) UpdateModelSetRule(ctx context.Context, id ModelSetRuleID, params *ModelSetRuleUpdateParams) (*ModelSetRule, error) {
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

	sqlText__ += "UPDATE model_set_rule SET "
	func() {
		needPrefix__ := false
		beforeWrite__ := func() {}
		if params.Order.IsSet() {
			needPrefix__ = true
			sqlText__ += "\"order\" = "
			sqlText__ += vars__.CreatePlaceholder("order", converters.OptionalValuer(params.Order, func(src__ int) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
			sqlText__ += ", "
		}
		if params.ModelProfileID.IsSet() {
			beforeWrite__()
			if needPrefix__ {
				sqlText__ += ", "
			}
			needPrefix__ = true
			sqlText__ += "model_profile_id = "
			sqlText__ += vars__.CreatePlaceholder("model_profile_id", converters.OptionalValuer(params.ModelProfileID, func(src__ ModelProfileID) driver.Valuer {
				return converters.EntityIDValuer(src__)
			}))
			sqlText__ += " "
		}
		if params.Complexity.IsSet() {
			beforeWrite__()
			if needPrefix__ {
				sqlText__ += ", "
			}
			needPrefix__ = true
			sqlText__ += "complexity = "
			sqlText__ += vars__.CreatePlaceholder("complexity", converters.OptionalValuer(params.Complexity, func(src__ model.Complexity) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
		}
		if params.MatchTags.IsSet() {
			beforeWrite__()
			if needPrefix__ {
				sqlText__ += ", "
			}
			needPrefix__ = true
			sqlText__ += "match_tags = "
			sqlText__ += vars__.CreatePlaceholder("match_tags", converters.JSONValuer(params.MatchTags))
			sqlText__ += " "
		}
	}()
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ ModelSetRule

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ModelSetID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.OptionalScanner(&result__.Complexity, func(dst__ *model.Complexity) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.MatchTags)

	cvt__5 := converters.EntityIDScanner(&result__.ModelProfileID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.EntityIDScanner(&result__.ModelProviderID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.JSONScanner(&result__.ModelProviderConfig)

	cvt__11 := converters.JSONScanner(&result__.ModelProfileConfig)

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

				case "model_set_id":
					targets__[i__] = cvt__1

				case "order":
					targets__[i__] = &result__.Order

				case "complexity":
					targets__[i__] = cvt__3

				case "match_tags":
					targets__[i__] = cvt__4

				case "model_profile_id":
					targets__[i__] = cvt__5

				case "model_provider_type":
					targets__[i__] = &result__.ModelProviderType

				case "model_provider_id":
					targets__[i__] = cvt__7

				case "model_provider_name":
					targets__[i__] = &result__.ModelProviderName

				case "model_provider_config":
					targets__[i__] = cvt__9

				case "model_profile_name":
					targets__[i__] = &result__.ModelProfileName

				case "model_profile_config":
					targets__[i__] = cvt__11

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
