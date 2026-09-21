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

type MemoryStoreScopeQueries struct {
	*generatedMemoryStoreScopeQueries
}

func NewMemoryStoreScopeQueries(db modelg.DB) MemoryStoreScopeQueries {
	return MemoryStoreScopeQueries{&generatedMemoryStoreScopeQueries{db}}
}

type generatedMemoryStoreScopeQueries struct {
	db modelg.DB
}

func (q *generatedMemoryStoreScopeQueries) getDb() modelg.DB {
	return q.db
}

var _ memoryStoreScopeQueries = (*generatedMemoryStoreScopeQueries)(nil)

func (q *generatedMemoryStoreScopeQueries) CreateMemoryStoreScope(ctx context.Context, params *MemoryStoreScopeCreateParams) (*MemoryStoreScope, error) {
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

	sqlText__ += "INSERT INTO memory_store_scope ( "
	sqlText__ += "memory_store_id, "
	sqlText__ += "description, "
	sqlText__ += "kind, "
	sqlText__ += "key, "
	sqlText__ += "value, "
	sqlText__ += "match, "
	sqlText__ += "extraction_enabled, "
	sqlText__ += "extraction_prompt, "
	sqlText__ += "extraction_model_profile_id, "
	sqlText__ += "consolidation_enabled, "
	sqlText__ += "consolidation_prompt, "
	sqlText__ += "consolidation_model_profile_id, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("memory_store_id", converters.EntityIDValuer(params.MemoryStoreID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", converters.OptionalValuer(params.Description, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("kind", params.Kind)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("key", params.Key)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("value", params.Value)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("match", params.Match)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("extraction_enabled", params.ExtractionEnabled)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("extraction_prompt", converters.OptionalValuer(params.ExtractionPrompt, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("extraction_model_profile_id", converters.OptionalValuer(params.ExtractionModelProfileID, func(src__ ModelProfileID) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("consolidation_enabled", params.ConsolidationEnabled)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("consolidation_prompt", converters.OptionalValuer(params.ConsolidationPrompt, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("consolidation_model_profile_id", converters.OptionalValuer(params.ConsolidationModelProfileID, func(src__ ModelProfileID) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ MemoryStoreScope

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MemoryStoreID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.ExtractionPrompt, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.OptionalScanner(&result__.ExtractionModelProfileID, func(dst__ *ModelProfileID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__11 := converters.OptionalScanner(&result__.ConsolidationPrompt, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.OptionalScanner(&result__.ConsolidationModelProfileID, func(dst__ *ModelProfileID) sql.Scanner {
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

				case "memory_store_id":
					targets__[i__] = cvt__1

				case "description":
					targets__[i__] = cvt__2

				case "kind":
					targets__[i__] = &result__.Kind

				case "key":
					targets__[i__] = &result__.Key

				case "value":
					targets__[i__] = &result__.Value

				case "match":
					targets__[i__] = &result__.Match

				case "extraction_enabled":
					targets__[i__] = &result__.ExtractionEnabled

				case "extraction_prompt":
					targets__[i__] = cvt__8

				case "extraction_model_profile_id":
					targets__[i__] = cvt__9

				case "consolidation_enabled":
					targets__[i__] = &result__.ConsolidationEnabled

				case "consolidation_prompt":
					targets__[i__] = cvt__11

				case "consolidation_model_profile_id":
					targets__[i__] = cvt__12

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

func (q *generatedMemoryStoreScopeQueries) DeleteMemoryStoreScope(ctx context.Context, id MemoryStoreScopeID) error {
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

	sqlText__ += "DELETE FROM memory_store_scope WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemoryStoreScopeQueries) DeleteMemoryStoreScopesByStore(ctx context.Context, memoryStoreID MemoryStoreID) error {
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

	sqlText__ += "DELETE FROM memory_store_scope WHERE memory_store_id = "
	sqlText__ += vars__.CreatePlaceholder("memory_store_id", converters.EntityIDValuer(memoryStoreID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemoryStoreScopeQueries) FindMemoryStoreScopes(ctx context.Context, memoryStoreID MemoryStoreID) ([]*MemoryStoreScope, error) {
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

	sqlText__ += "SELECT * FROM memory_store_scope "
	sqlText__ += "WHERE memory_store_id = "
	sqlText__ += vars__.CreatePlaceholder("memory_store_id", converters.EntityIDValuer(memoryStoreID))
	sqlText__ += " "
	sqlText__ += "ORDER BY key ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*MemoryStoreScope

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

		var result__ MemoryStoreScope

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.MemoryStoreID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.OptionalScanner(&result__.ExtractionPrompt, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.OptionalScanner(&result__.ExtractionModelProfileID, func(dst__ *ModelProfileID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__11 := converters.OptionalScanner(&result__.ConsolidationPrompt, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.OptionalScanner(&result__.ConsolidationModelProfileID, func(dst__ *ModelProfileID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "memory_store_id":
				targets__[i__] = cvt__1

			case "description":
				targets__[i__] = cvt__2

			case "kind":
				targets__[i__] = &result__.Kind

			case "key":
				targets__[i__] = &result__.Key

			case "value":
				targets__[i__] = &result__.Value

			case "match":
				targets__[i__] = &result__.Match

			case "extraction_enabled":
				targets__[i__] = &result__.ExtractionEnabled

			case "extraction_prompt":
				targets__[i__] = cvt__8

			case "extraction_model_profile_id":
				targets__[i__] = cvt__9

			case "consolidation_enabled":
				targets__[i__] = &result__.ConsolidationEnabled

			case "consolidation_prompt":
				targets__[i__] = cvt__11

			case "consolidation_model_profile_id":
				targets__[i__] = cvt__12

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

func (q *generatedMemoryStoreScopeQueries) GetMemoryStoreScope(ctx context.Context, id MemoryStoreScopeID) (*MemoryStoreScope, error) {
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

	sqlText__ += "SELECT * FROM memory_store_scope WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ MemoryStoreScope

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MemoryStoreID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.ExtractionPrompt, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.OptionalScanner(&result__.ExtractionModelProfileID, func(dst__ *ModelProfileID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__11 := converters.OptionalScanner(&result__.ConsolidationPrompt, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.OptionalScanner(&result__.ConsolidationModelProfileID, func(dst__ *ModelProfileID) sql.Scanner {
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

				case "memory_store_id":
					targets__[i__] = cvt__1

				case "description":
					targets__[i__] = cvt__2

				case "kind":
					targets__[i__] = &result__.Kind

				case "key":
					targets__[i__] = &result__.Key

				case "value":
					targets__[i__] = &result__.Value

				case "match":
					targets__[i__] = &result__.Match

				case "extraction_enabled":
					targets__[i__] = &result__.ExtractionEnabled

				case "extraction_prompt":
					targets__[i__] = cvt__8

				case "extraction_model_profile_id":
					targets__[i__] = cvt__9

				case "consolidation_enabled":
					targets__[i__] = &result__.ConsolidationEnabled

				case "consolidation_prompt":
					targets__[i__] = cvt__11

				case "consolidation_model_profile_id":
					targets__[i__] = cvt__12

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

func (q *generatedMemoryStoreScopeQueries) UpdateMemoryStoreScope(ctx context.Context, id MemoryStoreScopeID, params *MemoryStoreScopeUpdateParams) (*MemoryStoreScope, error) {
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

	sqlText__ += "UPDATE memory_store_scope "
	sqlText__ += "SET "
	sqlText__ += "updated_at = NOW() "
	if params.Description.IsSet() {
		sqlText__ += ", description = "
		sqlText__ += vars__.CreatePlaceholder("description", converters.OptionalValuer(params.Description, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.Match.IsSet() {
		sqlText__ += ", match = "
		sqlText__ += vars__.CreatePlaceholder("match", converters.OptionalValuer(params.Match, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ExtractionEnabled.IsSet() {
		sqlText__ += ", extraction_enabled = "
		sqlText__ += vars__.CreatePlaceholder("extraction_enabled", converters.OptionalValuer(params.ExtractionEnabled, func(src__ bool) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ExtractionPrompt.IsSet() {
		sqlText__ += ", extraction_prompt = "
		sqlText__ += vars__.CreatePlaceholder("extraction_prompt", converters.OptionalValuer(params.ExtractionPrompt, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ExtractionModelProfileID.IsSet() {
		sqlText__ += ", extraction_model_profile_id = "
		sqlText__ += vars__.CreatePlaceholder("extraction_model_profile_id", converters.OptionalValuer(params.ExtractionModelProfileID, func(src__ ModelProfileID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	if params.ConsolidationEnabled.IsSet() {
		sqlText__ += ", consolidation_enabled = "
		sqlText__ += vars__.CreatePlaceholder("consolidation_enabled", converters.OptionalValuer(params.ConsolidationEnabled, func(src__ bool) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ConsolidationPrompt.IsSet() {
		sqlText__ += ", consolidation_prompt = "
		sqlText__ += vars__.CreatePlaceholder("consolidation_prompt", converters.OptionalValuer(params.ConsolidationPrompt, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.ConsolidationModelProfileID.IsSet() {
		sqlText__ += ", consolidation_model_profile_id = "
		sqlText__ += vars__.CreatePlaceholder("consolidation_model_profile_id", converters.OptionalValuer(params.ConsolidationModelProfileID, func(src__ ModelProfileID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ MemoryStoreScope

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.MemoryStoreID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.OptionalScanner(&result__.Description, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.ExtractionPrompt, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.OptionalScanner(&result__.ExtractionModelProfileID, func(dst__ *ModelProfileID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__11 := converters.OptionalScanner(&result__.ConsolidationPrompt, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.OptionalScanner(&result__.ConsolidationModelProfileID, func(dst__ *ModelProfileID) sql.Scanner {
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

				case "memory_store_id":
					targets__[i__] = cvt__1

				case "description":
					targets__[i__] = cvt__2

				case "kind":
					targets__[i__] = &result__.Kind

				case "key":
					targets__[i__] = &result__.Key

				case "value":
					targets__[i__] = &result__.Value

				case "match":
					targets__[i__] = &result__.Match

				case "extraction_enabled":
					targets__[i__] = &result__.ExtractionEnabled

				case "extraction_prompt":
					targets__[i__] = cvt__8

				case "extraction_model_profile_id":
					targets__[i__] = cvt__9

				case "consolidation_enabled":
					targets__[i__] = &result__.ConsolidationEnabled

				case "consolidation_prompt":
					targets__[i__] = cvt__11

				case "consolidation_model_profile_id":
					targets__[i__] = cvt__12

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
