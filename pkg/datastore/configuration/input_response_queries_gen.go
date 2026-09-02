// Generated source. DO NOT EDIT
package configuration

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type InputResponseQueries struct {
	*generatedInputResponseQueries
}

func NewInputResponseQueries(db modelg.DB) InputResponseQueries {
	return InputResponseQueries{&generatedInputResponseQueries{db}}
}

type generatedInputResponseQueries struct {
	db modelg.DB
}

func (q *generatedInputResponseQueries) getDb() modelg.DB {
	return q.db
}

var _ inputResponseQueries = (*generatedInputResponseQueries)(nil)

func (q *generatedInputResponseQueries) CreateInputResponse(ctx context.Context, meshID MeshID, inputName string, params *InputResponseCreateParams) (*InputResponse, error) {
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

	sqlText__ += "INSERT INTO input_response ( "
	sqlText__ += "input_id, "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "message_type, "
	sqlText__ += "updated_at, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += "(SELECT id FROM input WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += "AND is_draft = true) AND name = "
	sqlText__ += vars__.CreatePlaceholder("input_name", inputName)
	sqlText__ += " "
	sqlText__ += ") , "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", params.Description)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("message_type", converters.SerializableTypeValuer(params.MessageType))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ InputResponse

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.InputID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.SerializableTypeScanner(&result__.MessageType)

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

func (q *generatedInputResponseQueries) CreateInputResponseForInput(ctx context.Context, inputID InputID, params *InputResponseCreateParams) (*InputResponse, error) {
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

	sqlText__ += "INSERT INTO input_response ( "
	sqlText__ += "input_id, "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "message_type, "
	sqlText__ += "updated_at, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("input_id", converters.EntityIDValuer(inputID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", params.Description)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("message_type", converters.SerializableTypeValuer(params.MessageType))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ InputResponse

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.InputID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.SerializableTypeScanner(&result__.MessageType)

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

func (q *generatedInputResponseQueries) DeleteInputResponse(ctx context.Context, meshID MeshID, inputName string, inputResponseName string) error {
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

	sqlText__ += "DELETE FROM input_response "
	sqlText__ += "WHERE input_id = (SELECT id FROM input WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += "AND is_draft = true) AND name = "
	sqlText__ += vars__.CreatePlaceholder("input_name", inputName)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND name = "
	sqlText__ += vars__.CreatePlaceholder("input_response_name", inputResponseName)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedInputResponseQueries) DeleteInputResponsesForInput(ctx context.Context, inputID InputID) error {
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

	sqlText__ += "DELETE FROM input_response "
	sqlText__ += "WHERE input_id = "
	sqlText__ += vars__.CreatePlaceholder("input_id", converters.EntityIDValuer(inputID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedInputResponseQueries) FindResponsesForInput(ctx context.Context, inputID InputID) ([]*InputResponse, error) {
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

	sqlText__ += "SELECT * FROM input_response WHERE input_id = "
	sqlText__ += vars__.CreatePlaceholder("input_id", converters.EntityIDValuer(inputID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC; "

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

func (q *generatedInputResponseQueries) UpdateInputResponse(ctx context.Context, meshID MeshID, inputName string, inputResponseName string, params *InputResponseUpdateParams) (*InputResponse, error) {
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

	sqlText__ += "UPDATE input_response SET "
	sqlText__ += "updated_at = NOW() "
	if params.Name.IsSet() {
		sqlText__ += ",name = "
		sqlText__ += vars__.CreatePlaceholder("name", converters.OptionalValuer(params.Name, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.Description.IsSet() {
		sqlText__ += ",description = "
		sqlText__ += vars__.CreatePlaceholder("description", converters.OptionalValuer(params.Description, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.MessageType.IsSet() {
		sqlText__ += ",message_type = "
		sqlText__ += vars__.CreatePlaceholder("message_type", converters.OptionalValuer(params.MessageType, func(src__ *serializable.TMap) driver.Valuer {
			return converters.SerializableTypeValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "WHERE "
	sqlText__ += "input_id = (SELECT id FROM input WHERE mesh_version_id = (SELECT id FROM mesh_version WHERE mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", converters.EntityIDValuer(meshID))
	sqlText__ += " "
	sqlText__ += "AND is_draft = true) AND name = "
	sqlText__ += vars__.CreatePlaceholder("input_name", inputName)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND name = "
	sqlText__ += vars__.CreatePlaceholder("input_response_name", inputResponseName)
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ InputResponse

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.InputID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.SerializableTypeScanner(&result__.MessageType)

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
