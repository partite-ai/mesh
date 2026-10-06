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

type SkillFileQueries struct {
	*generatedSkillFileQueries
}

func NewSkillFileQueries(db modelg.DB) SkillFileQueries {
	return SkillFileQueries{&generatedSkillFileQueries{db}}
}

type generatedSkillFileQueries struct {
	db modelg.DB
}

func (q *generatedSkillFileQueries) getDb() modelg.DB {
	return q.db
}

var _ skillFileQueries = (*generatedSkillFileQueries)(nil)

func (q *generatedSkillFileQueries) CopySkillFiles(ctx context.Context, fromSkillID SkillID, toSkillID SkillID) error {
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

	sqlText__ += "INSERT INTO skill_file ( "
	sqlText__ += "skill_id, "
	sqlText__ += "path, "
	sqlText__ += "content, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") SELECT "
	sqlText__ += vars__.CreatePlaceholder("to_skill_id", converters.EntityIDValuer(toSkillID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "path, "
	sqlText__ += "content, "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += "FROM skill_file "
	sqlText__ += "WHERE skill_id = "
	sqlText__ += vars__.CreatePlaceholder("from_skill_id", converters.EntityIDValuer(fromSkillID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedSkillFileQueries) CreateSkillFile(ctx context.Context, params *SkillFileCreateParams) (*SkillFile, error) {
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

	sqlText__ += "INSERT INTO skill_file ( "
	sqlText__ += "skill_id, "
	sqlText__ += "path, "
	sqlText__ += "content, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("skill_id", converters.EntityIDValuer(params.SkillID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("path", params.Path)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("content", params.Content)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING id, skill_id, path, octet_length(content) AS size, created_at, updated_at; "

	var result__ SkillFile

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.SkillID, func(dst__ *int64) sql.Scanner {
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

				case "skill_id":
					targets__[i__] = cvt__1

				case "path":
					targets__[i__] = &result__.Path

				case "content":
					targets__[i__] = &result__.Content

				case "size":
					targets__[i__] = &result__.Size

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

func (q *generatedSkillFileQueries) DeleteSkillFileByPath(ctx context.Context, skillID SkillID, path string) error {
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

	sqlText__ += "DELETE FROM skill_file WHERE skill_id = "
	sqlText__ += vars__.CreatePlaceholder("skill_id", converters.EntityIDValuer(skillID))
	sqlText__ += " "
	sqlText__ += "AND path = "
	sqlText__ += vars__.CreatePlaceholder("path", path)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedSkillFileQueries) DeleteSkillFilesForSkill(ctx context.Context, skillID SkillID) error {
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

	sqlText__ += "DELETE FROM skill_file WHERE skill_id = "
	sqlText__ += vars__.CreatePlaceholder("skill_id", converters.EntityIDValuer(skillID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedSkillFileQueries) FindSkillFilesForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*SkillFile, error) {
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
	sqlText__ += "skill_file.id, "
	sqlText__ += "skill_file.skill_id, "
	sqlText__ += "skill_file.path, "
	sqlText__ += "octet_length(skill_file.content) AS size, "
	sqlText__ += "skill_file.created_at, "
	sqlText__ += "skill_file.updated_at "
	sqlText__ += "FROM skill_agent_association "
	sqlText__ += "INNER JOIN skill_file ON skill_agent_association.skill_id = skill_file.skill_id "
	sqlText__ += "WHERE skill_agent_association.agent_version_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "AND skill_file.path <> 'SKILL.md' "
	sqlText__ += "ORDER BY skill_file.skill_id, skill_file.path; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*SkillFile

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

		var result__ SkillFile

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.SkillID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "skill_id":
				targets__[i__] = cvt__1

			case "path":
				targets__[i__] = &result__.Path

			case "content":
				targets__[i__] = &result__.Content

			case "size":
				targets__[i__] = &result__.Size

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

func (q *generatedSkillFileQueries) FindSkillFilesForSkill(ctx context.Context, skillID SkillID) ([]*SkillFile, error) {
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

	sqlText__ += "SELECT id, skill_id, path, octet_length(content) AS size, created_at, updated_at "
	sqlText__ += "FROM skill_file "
	sqlText__ += "WHERE skill_id = "
	sqlText__ += vars__.CreatePlaceholder("skill_id", converters.EntityIDValuer(skillID))
	sqlText__ += " "
	sqlText__ += "ORDER BY path; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*SkillFile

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

		var result__ SkillFile

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.SkillID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "skill_id":
				targets__[i__] = cvt__1

			case "path":
				targets__[i__] = &result__.Path

			case "content":
				targets__[i__] = &result__.Content

			case "size":
				targets__[i__] = &result__.Size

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

func (q *generatedSkillFileQueries) FindSkillFilesWithContentForSkill(ctx context.Context, skillID SkillID) ([]*SkillFile, error) {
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

	sqlText__ += "SELECT id, skill_id, path, content, octet_length(content) AS size, created_at, updated_at "
	sqlText__ += "FROM skill_file "
	sqlText__ += "WHERE skill_id = "
	sqlText__ += vars__.CreatePlaceholder("skill_id", converters.EntityIDValuer(skillID))
	sqlText__ += " "
	sqlText__ += "ORDER BY path; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*SkillFile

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

		var result__ SkillFile

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.SkillID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "skill_id":
				targets__[i__] = cvt__1

			case "path":
				targets__[i__] = &result__.Path

			case "content":
				targets__[i__] = &result__.Content

			case "size":
				targets__[i__] = &result__.Size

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

func (q *generatedSkillFileQueries) GetSkillFile(ctx context.Context, id SkillFileID) (*SkillFile, error) {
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

	sqlText__ += "SELECT id, skill_id, path, content, octet_length(content) AS size, created_at, updated_at "
	sqlText__ += "FROM skill_file "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ SkillFile

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.SkillID, func(dst__ *int64) sql.Scanner {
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

				case "skill_id":
					targets__[i__] = cvt__1

				case "path":
					targets__[i__] = &result__.Path

				case "content":
					targets__[i__] = &result__.Content

				case "size":
					targets__[i__] = &result__.Size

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

func (q *generatedSkillFileQueries) GetSkillFileByPath(ctx context.Context, skillID SkillID, path string) (*SkillFile, error) {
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

	sqlText__ += "SELECT id, skill_id, path, content, octet_length(content) AS size, created_at, updated_at "
	sqlText__ += "FROM skill_file "
	sqlText__ += "WHERE skill_id = "
	sqlText__ += vars__.CreatePlaceholder("skill_id", converters.EntityIDValuer(skillID))
	sqlText__ += " "
	sqlText__ += "AND path = "
	sqlText__ += vars__.CreatePlaceholder("path", path)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ SkillFile

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.SkillID, func(dst__ *int64) sql.Scanner {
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

				case "skill_id":
					targets__[i__] = cvt__1

				case "path":
					targets__[i__] = &result__.Path

				case "content":
					targets__[i__] = &result__.Content

				case "size":
					targets__[i__] = &result__.Size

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

func (q *generatedSkillFileQueries) UpsertSkillFile(ctx context.Context, skillID SkillID, path string, content string) error {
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

	sqlText__ += "INSERT INTO skill_file ( "
	sqlText__ += "skill_id, "
	sqlText__ += "path, "
	sqlText__ += "content, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("skill_id", converters.EntityIDValuer(skillID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("path", path)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("content", content)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") ON CONFLICT (skill_id, path) DO UPDATE "
	sqlText__ += "SET content = excluded.content, "
	sqlText__ += "updated_at = NOW(); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
