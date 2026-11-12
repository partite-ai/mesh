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

type LinkQueries struct {
	*generatedLinkQueries
}

func NewLinkQueries(db modelg.DB) LinkQueries {
	return LinkQueries{&generatedLinkQueries{db}}
}

type generatedLinkQueries struct {
	db modelg.DB
}

func (q *generatedLinkQueries) getDb() modelg.DB {
	return q.db
}

var _ linkQueries = (*generatedLinkQueries)(nil)

func (q *generatedLinkQueries) CreateLink(ctx context.Context, params *LinkCreateParams) (*Link, error) {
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

	sqlText__ += "INSERT INTO link ( "
	sqlText__ += "mesh_version_id, "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "from_agent_version_id, "
	sqlText__ += "to_agent_version_id, "
	sqlText__ += "transfers_control, "
	sqlText__ += "updated_at, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(params.MeshVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", converters.OptionalValuer(params.Description, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("from_agent_version_id", converters.EntityIDValuer(params.FromAgentVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("to_agent_version_id", converters.EntityIDValuer(params.ToAgentVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("transfers_control", params.TransfersControl)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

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

func (q *generatedLinkQueries) DeleteLink(ctx context.Context, id LinkID) error {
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

	sqlText__ += "DELETE FROM link WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedLinkQueries) FindInboundLinksForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*Link, error) {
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

	sqlText__ += "SELECT * FROM link WHERE to_agent_version_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "; "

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

func (q *generatedLinkQueries) FindLinksForMeshVersion(ctx context.Context, meshVersionID MeshVersionID) ([]*Link, error) {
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

	sqlText__ += "SELECT * FROM link WHERE mesh_version_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", converters.EntityIDValuer(meshVersionID))
	sqlText__ += " "
	sqlText__ += "; "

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

func (q *generatedLinkQueries) FindOutboundLinksForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*Link, error) {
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

	sqlText__ += "SELECT * FROM link WHERE from_agent_version_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "; "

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

func (q *generatedLinkQueries) Get(ctx context.Context, ID LinkID) (*Link, error) {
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

	sqlText__ += "SELECT * FROM link WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(ID))
	sqlText__ += " "
	sqlText__ += "; "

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

func (q *generatedLinkQueries) GetDraftLinkByStableID(ctx context.Context, stableID LinkStableID) (*Link, error) {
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

	sqlText__ += "SELECT link.* FROM link "
	sqlText__ += "INNER JOIN mesh_version mv ON link.mesh_version_id = mv.id "
	sqlText__ += "WHERE mv.is_draft AND link.stable_id = "
	sqlText__ += vars__.CreatePlaceholder("stable_id", stableID)
	sqlText__ += " "
	sqlText__ += "; "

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

func (q *generatedLinkQueries) UpdateLink(ctx context.Context, id LinkID, params *LinkUpdateParams) (*Link, error) {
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

	sqlText__ += "UPDATE link SET "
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
	if params.TransfersControl.IsSet() {
		sqlText__ += ",transfers_control = "
		sqlText__ += vars__.CreatePlaceholder("transfers_control", converters.OptionalValuer(params.TransfersControl, func(src__ bool) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.NewFromAgentVersionID.IsSet() {
		sqlText__ += ",from_agent_version_id = "
		sqlText__ += vars__.CreatePlaceholder("new_from_agent_version_id", converters.OptionalValuer(params.NewFromAgentVersionID, func(src__ AgentVersionID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	if params.NewToAgentVersionID.IsSet() {
		sqlText__ += ",to_agent_version_id = "
		sqlText__ += vars__.CreatePlaceholder("new_to_agent_version_id", converters.OptionalValuer(params.NewToAgentVersionID, func(src__ AgentVersionID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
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
