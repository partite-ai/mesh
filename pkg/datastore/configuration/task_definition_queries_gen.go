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
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type TaskDefinitionQueries struct {
	*generatedTaskDefinitionQueries
}

func NewTaskDefinitionQueries(db modelg.DB) TaskDefinitionQueries {
	return TaskDefinitionQueries{&generatedTaskDefinitionQueries{db}}
}

type generatedTaskDefinitionQueries struct {
	db modelg.DB
}

func (q *generatedTaskDefinitionQueries) getDb() modelg.DB {
	return q.db
}

var _ taskDefinitionQueries = (*generatedTaskDefinitionQueries)(nil)

func (q *generatedTaskDefinitionQueries) CreateTaskDefinition(ctx context.Context, params *TaskDefinitionCreateParams) (*TaskDefinition, error) {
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

	sqlText__ += "INSERT INTO task_definition ( "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "input_message_type, "
	sqlText__ += "output_message_type, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", params.Description)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("input_message_type", converters.SerializableTypeValuer(params.InputMessageType))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("output_message_type", converters.SerializableTypeValuer(params.OutputMessageType))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ TaskDefinition

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.SerializableTypeScanner(&result__.InputMessageType)

	cvt__4 := converters.SerializableTypeScanner(&result__.OutputMessageType)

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
					targets__[i__] = &result__.Description

				case "input_message_type":
					targets__[i__] = cvt__3

				case "output_message_type":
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

func (q *generatedTaskDefinitionQueries) DeleteTaskDefinition(ctx context.Context, id TaskDefinitionID) error {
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

	sqlText__ += "DELETE FROM task_definition WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedTaskDefinitionQueries) FindAllTaskDefinitions(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[TaskDefinition, string], error) {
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
	sqlText__ += "description, "
	sqlText__ += "input_message_type, "
	sqlText__ += "output_message_type, "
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
	sqlText__ += "task_definition "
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
			sqlText__ += "name LIKE '%' || "
			sqlText__ += vars__.CreatePlaceholder("query", converters.OptionalValuer(page.Query, func(src__ string) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
			sqlText__ += "|| '%' "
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

	var allRows__ []*common.PagedRow[TaskDefinition, string]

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

		var result__ common.PagedRow[TaskDefinition, string]

		cvt__3 := converters.EntityIDScanner(&result__.Row.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.SerializableTypeScanner(&result__.Row.InputMessageType)

		cvt__7 := converters.SerializableTypeScanner(&result__.Row.OutputMessageType)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__3

			case "name":
				targets__[i__] = &result__.Row.Name

			case "description":
				targets__[i__] = &result__.Row.Description

			case "input_message_type":
				targets__[i__] = cvt__6

			case "output_message_type":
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

func (q *generatedTaskDefinitionQueries) FindAllTaskDefinitionsCount(ctx context.Context, query optional.Optional[string]) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM task_definition "
	if query.IsSet() {
		sqlText__ += "WHERE "
		sqlText__ += "name LIKE '%' || "
		sqlText__ += vars__.CreatePlaceholder("query", converters.OptionalValuer(query, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
		sqlText__ += "|| '%' "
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

func (q *generatedTaskDefinitionQueries) FindTaskDefinitionsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*TaskDefinition, error) {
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
	sqlText__ += "task_definition.id, "
	sqlText__ += "task_definition.name, "
	sqlText__ += "task_definition.description, "
	sqlText__ += "task_definition.input_message_type, "
	sqlText__ += "task_definition.output_message_type, "
	sqlText__ += "task_definition.created_at, "
	sqlText__ += "task_definition.updated_at "
	sqlText__ += "FROM task_agent_association "
	sqlText__ += "INNER JOIN task_definition ON task_agent_association.task_definition_id = task_definition.id "
	sqlText__ += "WHERE task_agent_association.agent_version_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*TaskDefinition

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

		var result__ TaskDefinition

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.SerializableTypeScanner(&result__.InputMessageType)

		cvt__4 := converters.SerializableTypeScanner(&result__.OutputMessageType)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "name":
				targets__[i__] = &result__.Name

			case "description":
				targets__[i__] = &result__.Description

			case "input_message_type":
				targets__[i__] = cvt__3

			case "output_message_type":
				targets__[i__] = cvt__4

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

func (q *generatedTaskDefinitionQueries) GetTaskDefinition(ctx context.Context, id TaskDefinitionID) (*TaskDefinition, error) {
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

	sqlText__ += "SELECT id, name, description, input_message_type, output_message_type, created_at, updated_at "
	sqlText__ += "FROM task_definition "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TaskDefinition

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.SerializableTypeScanner(&result__.InputMessageType)

	cvt__4 := converters.SerializableTypeScanner(&result__.OutputMessageType)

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
					targets__[i__] = &result__.Description

				case "input_message_type":
					targets__[i__] = cvt__3

				case "output_message_type":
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

func (q *generatedTaskDefinitionQueries) GetTaskDefinitionAgentCount(ctx context.Context, taskDefinitionID TaskDefinitionID) (int, error) {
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
	sqlText__ += "FROM task_agent_association "
	sqlText__ += "INNER JOIN agent_version ON task_agent_association.agent_version_id = agent_version.id "
	sqlText__ += "INNER JOIN agent ON agent_version.agent_id = agent.id "
	sqlText__ += "WHERE task_definition_id = "
	sqlText__ += vars__.CreatePlaceholder("task_definition_id", converters.EntityIDValuer(taskDefinitionID))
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

func (q *generatedTaskDefinitionQueries) GetTaskDefinitionByName(ctx context.Context, name string) (*TaskDefinition, error) {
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

	sqlText__ += "SELECT id, name, description, input_message_type, output_message_type, created_at, updated_at "
	sqlText__ += "FROM task_definition "
	sqlText__ += "WHERE name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ TaskDefinition

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.SerializableTypeScanner(&result__.InputMessageType)

	cvt__4 := converters.SerializableTypeScanner(&result__.OutputMessageType)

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
					targets__[i__] = &result__.Description

				case "input_message_type":
					targets__[i__] = cvt__3

				case "output_message_type":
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

func (q *generatedTaskDefinitionQueries) UpdateTaskDefinition(ctx context.Context, id TaskDefinitionID, params *TaskDefinitionUpdateParams) (*TaskDefinition, error) {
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

	sqlText__ += "UPDATE task_definition "
	sqlText__ += "SET updated_at = NOW() "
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
	if params.InputMessageType.IsSet() {
		sqlText__ += ", input_message_type = "
		sqlText__ += vars__.CreatePlaceholder("input_message_type", converters.OptionalValuer(params.InputMessageType, func(src__ *serializable.TMap) driver.Valuer {
			return converters.SerializableTypeValuer(src__)
		}))
		sqlText__ += " "
	}
	if params.OutputMessageType.IsSet() {
		sqlText__ += ", output_message_type = "
		sqlText__ += vars__.CreatePlaceholder("output_message_type", converters.OptionalValuer(params.OutputMessageType, func(src__ *serializable.TMap) driver.Valuer {
			return converters.SerializableTypeValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ TaskDefinition

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.SerializableTypeScanner(&result__.InputMessageType)

	cvt__4 := converters.SerializableTypeScanner(&result__.OutputMessageType)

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
					targets__[i__] = &result__.Description

				case "input_message_type":
					targets__[i__] = cvt__3

				case "output_message_type":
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
