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
	"github.com/partite-ai/mesh/pkg/runtime/model"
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

type AgentVersionQueries struct {
	*generatedAgentVersionQueries
}

func NewAgentVersionQueries(db modelg.DB) AgentVersionQueries {
	return AgentVersionQueries{&generatedAgentVersionQueries{db}}
}

type generatedAgentVersionQueries struct {
	db modelg.DB
}

func (q *generatedAgentVersionQueries) getDb() modelg.DB {
	return q.db
}

var _ agentVersionQueries = (*generatedAgentVersionQueries)(nil)

func (q *generatedAgentVersionQueries) CreateAgentVersion(ctx context.Context, params *AgentVersionCreateParams) (*AgentVersion, error) {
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

	sqlText__ += "WITH old_version AS MATERIALIZED ( "
	sqlText__ += "SELECT "
	sqlText__ += "* "
	sqlText__ += "FROM "
	sqlText__ += "agent_version "
	sqlText__ += "WHERE "
	sqlText__ += "agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(params.AgentID))
	sqlText__ += " "
	sqlText__ += "AND is_latest = true "
	sqlText__ += ") "
	sqlText__ += "INSERT INTO agent_version ( "
	sqlText__ += "agent_id, "
	sqlText__ += "is_latest, "
	sqlText__ += "ordinal, "
	sqlText__ += "label, "
	sqlText__ += "identity, "
	sqlText__ += "task_instructions, "
	sqlText__ += "model_complexity, "
	sqlText__ += "input_message_type, "
	sqlText__ += "send_thinking_to_user, "
	sqlText__ += "send_messages_to_user, "
	sqlText__ += "ask_questions_to_user, "
	sqlText__ += "preserve_conversation_history, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(params.AgentID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "true, "
	sqlText__ += "(SELECT COALESCE(MAX(ordinal)+1, 1) FROM agent_version WHERE agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(params.AgentID))
	sqlText__ += " "
	sqlText__ += ") , "
	sqlText__ += vars__.CreatePlaceholder("label", converters.OptionalValuer(params.Label, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("identity.IsSet", params.Identity.IsSet())
	sqlText__ += " "
	sqlText__ += "OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN "
	sqlText__ += vars__.CreatePlaceholder("identity", converters.OptionalValuer(params.Identity, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += "ELSE (SELECT identity FROM old_version) END, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("task_instructions.IsSet", params.TaskInstructions.IsSet())
	sqlText__ += " "
	sqlText__ += "OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN "
	sqlText__ += vars__.CreatePlaceholder("task_instructions", converters.OptionalValuer(params.TaskInstructions, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += "ELSE (SELECT task_instructions FROM old_version) END, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("model_complexity.IsSet", params.ModelComplexity.IsSet())
	sqlText__ += " "
	sqlText__ += "OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN COALESCE( "
	sqlText__ += vars__.CreatePlaceholder("model_complexity", converters.OptionalValuer(params.ModelComplexity, func(src__ model.Complexity) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", 0) ELSE (SELECT model_complexity FROM old_version) END, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("input_message_type.IsSet", params.InputMessageType.IsSet())
	sqlText__ += " "
	sqlText__ += "OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN "
	sqlText__ += vars__.CreatePlaceholder("input_message_type", converters.OptionalValuer(params.InputMessageType, func(src__ *serializable.TMap) driver.Valuer {
		return converters.SerializableTypeValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += "ELSE (SELECT input_message_type FROM old_version) END, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("send_thinking_to_user.IsSet", params.SendThinkingToUser.IsSet())
	sqlText__ += " "
	sqlText__ += "OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN "
	sqlText__ += vars__.CreatePlaceholder("send_thinking_to_user", converters.OptionalValuer(params.SendThinkingToUser, func(src__ bool) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += "ELSE (SELECT send_thinking_to_user FROM old_version) END, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("send_messages_to_user.IsSet", params.SendMessagesToUser.IsSet())
	sqlText__ += " "
	sqlText__ += "OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN "
	sqlText__ += vars__.CreatePlaceholder("send_messages_to_user", converters.OptionalValuer(params.SendMessagesToUser, func(src__ bool) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += "ELSE (SELECT send_messages_to_user FROM old_version) END, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("ask_questions_to_user.IsSet", params.AskQuestionsToUser.IsSet())
	sqlText__ += " "
	sqlText__ += "OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN "
	sqlText__ += vars__.CreatePlaceholder("ask_questions_to_user", converters.OptionalValuer(params.AskQuestionsToUser, func(src__ bool) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += "ELSE (SELECT ask_questions_to_user FROM old_version) END, "
	sqlText__ += "CASE WHEN "
	sqlText__ += vars__.CreatePlaceholder("preserve_conversation_history.IsSet", params.PreserveConversationHistory.IsSet())
	sqlText__ += " "
	sqlText__ += "OR (SELECT COUNT(*) AS cnt FROM old_version) = 0 THEN "
	sqlText__ += vars__.CreatePlaceholder("preserve_conversation_history", converters.OptionalValuer(params.PreserveConversationHistory, func(src__ bool) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += "ELSE (SELECT preserve_conversation_history FROM old_version) END, "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ AgentVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.AgentID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Identity, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.JSONScanner(&result__.Tags)

	cvt__9 := converters.SerializableTypeScanner(&result__.InputMessageType)

	cvt__10 := converters.OptionalScanner(&result__.SendThinkingToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__11 := converters.OptionalScanner(&result__.SendMessagesToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.OptionalScanner(&result__.AskQuestionsToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__13 := converters.OptionalScanner(&result__.PreserveConversationHistory, func(dst__ *bool) sql.Scanner {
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

				case "agent_id":
					targets__[i__] = cvt__1

				case "is_latest":
					targets__[i__] = &result__.IsLatest

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__4

				case "identity":
					targets__[i__] = cvt__5

				case "task_instructions":
					targets__[i__] = &result__.TaskInstructions

				case "tags":
					targets__[i__] = cvt__7

				case "model_complexity":
					targets__[i__] = &result__.ModelComplexity

				case "input_message_type":
					targets__[i__] = cvt__9

				case "send_thinking_to_user":
					targets__[i__] = cvt__10

				case "send_messages_to_user":
					targets__[i__] = cvt__11

				case "ask_questions_to_user":
					targets__[i__] = cvt__12

				case "preserve_conversation_history":
					targets__[i__] = cvt__13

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

func (q *generatedAgentVersionQueries) DeleteAgentVersion(ctx context.Context, agentVersionID AgentVersionID) error {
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

	sqlText__ += "DELETE FROM agent_version "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedAgentVersionQueries) FindAllAgentVersions(ctx context.Context, agentID AgentID, page *common.OrderByDefaultPageParameters[int], query optional.Optional[string]) (common.PagedRowSet[AgentVersion, int], error) {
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
	sqlText__ += "av.*, "
	sqlText__ += "a.tags AS tags, "
	sqlText__ += "ordinal as __cursor "
	sqlText__ += "FROM "
	sqlText__ += "agent_version av "
	sqlText__ += "INNER JOIN "
	sqlText__ += "agent a ON av.agent_id = a.id "
	sqlText__ += "WHERE "
	sqlText__ += "agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(agentID))
	sqlText__ += " "
	sqlText__ += ") av "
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
			sqlText__ += "SELECT rowid FROM agent_version_search(partite_search_query( "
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

	var allRows__ []*common.PagedRow[AgentVersion, int]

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

		var result__ common.PagedRow[AgentVersion, int]

		cvt__3 := converters.EntityIDScanner(&result__.Row.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.EntityIDScanner(&result__.Row.AgentID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.OptionalScanner(&result__.Row.Label, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.OptionalScanner(&result__.Row.Identity, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.JSONScanner(&result__.Row.Tags)

		cvt__12 := converters.SerializableTypeScanner(&result__.Row.InputMessageType)

		cvt__13 := converters.OptionalScanner(&result__.Row.SendThinkingToUser, func(dst__ *bool) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__14 := converters.OptionalScanner(&result__.Row.SendMessagesToUser, func(dst__ *bool) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__15 := converters.OptionalScanner(&result__.Row.AskQuestionsToUser, func(dst__ *bool) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__16 := converters.OptionalScanner(&result__.Row.PreserveConversationHistory, func(dst__ *bool) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__3

			case "agent_id":
				targets__[i__] = cvt__4

			case "is_latest":
				targets__[i__] = &result__.Row.IsLatest

			case "ordinal":
				targets__[i__] = &result__.Row.Ordinal

			case "label":
				targets__[i__] = cvt__7

			case "identity":
				targets__[i__] = cvt__8

			case "task_instructions":
				targets__[i__] = &result__.Row.TaskInstructions

			case "tags":
				targets__[i__] = cvt__10

			case "model_complexity":
				targets__[i__] = &result__.Row.ModelComplexity

			case "input_message_type":
				targets__[i__] = cvt__12

			case "send_thinking_to_user":
				targets__[i__] = cvt__13

			case "send_messages_to_user":
				targets__[i__] = cvt__14

			case "ask_questions_to_user":
				targets__[i__] = cvt__15

			case "preserve_conversation_history":
				targets__[i__] = cvt__16

			case "created_at":
				targets__[i__] = &result__.Row.CreatedAt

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

func (q *generatedAgentVersionQueries) FindAllAgentVersionsCount(ctx context.Context, agentID AgentID, query optional.Optional[string]) (int, error) {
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
	sqlText__ += "agent_version "
	sqlText__ += "WHERE "
	sqlText__ += "agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(agentID))
	sqlText__ += " "
	if query.IsSet() {
		sqlText__ += "AND "
		sqlText__ += "id IN ( "
		sqlText__ += "SELECT rowid FROM agent_version_search(partite_search_query( "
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

func (q *generatedAgentVersionQueries) GetAgentVersion(ctx context.Context, id AgentVersionID) (*AgentVersion, error) {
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
	sqlText__ += "av.*, "
	sqlText__ += "a.tags AS tags "
	sqlText__ += "FROM "
	sqlText__ += "agent_version av "
	sqlText__ += "INNER JOIN "
	sqlText__ += "agent a ON av.agent_id = a.id "
	sqlText__ += "WHERE "
	sqlText__ += "av.id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ AgentVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.AgentID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Identity, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.JSONScanner(&result__.Tags)

	cvt__9 := converters.SerializableTypeScanner(&result__.InputMessageType)

	cvt__10 := converters.OptionalScanner(&result__.SendThinkingToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__11 := converters.OptionalScanner(&result__.SendMessagesToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.OptionalScanner(&result__.AskQuestionsToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__13 := converters.OptionalScanner(&result__.PreserveConversationHistory, func(dst__ *bool) sql.Scanner {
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

				case "agent_id":
					targets__[i__] = cvt__1

				case "is_latest":
					targets__[i__] = &result__.IsLatest

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__4

				case "identity":
					targets__[i__] = cvt__5

				case "task_instructions":
					targets__[i__] = &result__.TaskInstructions

				case "tags":
					targets__[i__] = cvt__7

				case "model_complexity":
					targets__[i__] = &result__.ModelComplexity

				case "input_message_type":
					targets__[i__] = cvt__9

				case "send_thinking_to_user":
					targets__[i__] = cvt__10

				case "send_messages_to_user":
					targets__[i__] = cvt__11

				case "ask_questions_to_user":
					targets__[i__] = cvt__12

				case "preserve_conversation_history":
					targets__[i__] = cvt__13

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

func (q *generatedAgentVersionQueries) GetLatestAgentVersion(ctx context.Context, agentID AgentID) (*AgentVersion, error) {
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
	sqlText__ += "av.*, "
	sqlText__ += "a.tags AS tags "
	sqlText__ += "FROM "
	sqlText__ += "agent_version av "
	sqlText__ += "INNER JOIN "
	sqlText__ += "agent a ON av.agent_id = a.id "
	sqlText__ += "WHERE "
	sqlText__ += "agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(agentID))
	sqlText__ += " "
	sqlText__ += "AND is_latest = true; "

	var result__ AgentVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.AgentID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Identity, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.JSONScanner(&result__.Tags)

	cvt__9 := converters.SerializableTypeScanner(&result__.InputMessageType)

	cvt__10 := converters.OptionalScanner(&result__.SendThinkingToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__11 := converters.OptionalScanner(&result__.SendMessagesToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.OptionalScanner(&result__.AskQuestionsToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__13 := converters.OptionalScanner(&result__.PreserveConversationHistory, func(dst__ *bool) sql.Scanner {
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

				case "agent_id":
					targets__[i__] = cvt__1

				case "is_latest":
					targets__[i__] = &result__.IsLatest

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__4

				case "identity":
					targets__[i__] = cvt__5

				case "task_instructions":
					targets__[i__] = &result__.TaskInstructions

				case "tags":
					targets__[i__] = cvt__7

				case "model_complexity":
					targets__[i__] = &result__.ModelComplexity

				case "input_message_type":
					targets__[i__] = cvt__9

				case "send_thinking_to_user":
					targets__[i__] = cvt__10

				case "send_messages_to_user":
					targets__[i__] = cvt__11

				case "ask_questions_to_user":
					targets__[i__] = cvt__12

				case "preserve_conversation_history":
					targets__[i__] = cvt__13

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

func (q *generatedAgentVersionQueries) LabelAgentVersion(ctx context.Context, agentVersionID AgentVersionID, label string) (*AgentVersion, error) {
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

	sqlText__ += "UPDATE agent_version "
	sqlText__ += "SET "
	sqlText__ += "label = "
	sqlText__ += vars__.CreatePlaceholder("label", label)
	sqlText__ += " "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ AgentVersion

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.AgentID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.Label, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.Identity, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.JSONScanner(&result__.Tags)

	cvt__9 := converters.SerializableTypeScanner(&result__.InputMessageType)

	cvt__10 := converters.OptionalScanner(&result__.SendThinkingToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__11 := converters.OptionalScanner(&result__.SendMessagesToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.OptionalScanner(&result__.AskQuestionsToUser, func(dst__ *bool) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__13 := converters.OptionalScanner(&result__.PreserveConversationHistory, func(dst__ *bool) sql.Scanner {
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

				case "agent_id":
					targets__[i__] = cvt__1

				case "is_latest":
					targets__[i__] = &result__.IsLatest

				case "ordinal":
					targets__[i__] = &result__.Ordinal

				case "label":
					targets__[i__] = cvt__4

				case "identity":
					targets__[i__] = cvt__5

				case "task_instructions":
					targets__[i__] = &result__.TaskInstructions

				case "tags":
					targets__[i__] = cvt__7

				case "model_complexity":
					targets__[i__] = &result__.ModelComplexity

				case "input_message_type":
					targets__[i__] = cvt__9

				case "send_thinking_to_user":
					targets__[i__] = cvt__10

				case "send_messages_to_user":
					targets__[i__] = cvt__11

				case "ask_questions_to_user":
					targets__[i__] = cvt__12

				case "preserve_conversation_history":
					targets__[i__] = cvt__13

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
