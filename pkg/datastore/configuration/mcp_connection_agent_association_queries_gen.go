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

type McpConnectionAgentAssociationQueries struct {
	*generatedMcpConnectionAgentAssociationQueries
}

func NewMcpConnectionAgentAssociationQueries(db modelg.DB) McpConnectionAgentAssociationQueries {
	return McpConnectionAgentAssociationQueries{&generatedMcpConnectionAgentAssociationQueries{db}}
}

type generatedMcpConnectionAgentAssociationQueries struct {
	db modelg.DB
}

func (q *generatedMcpConnectionAgentAssociationQueries) getDb() modelg.DB {
	return q.db
}

var _ mcpConnectionAgentAssociationQueries = (*generatedMcpConnectionAgentAssociationQueries)(nil)

func (q *generatedMcpConnectionAgentAssociationQueries) FindMcpConnectionAgentAssociationsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*McpConnectionAgentAssociation, error) {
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
	sqlText__ += "mcp_connection_agent_association a "
	sqlText__ += "WHERE "
	sqlText__ += "a.agent_version_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*McpConnectionAgentAssociation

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

		var result__ McpConnectionAgentAssociation

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.AgentVersionID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.EntityIDScanner(&result__.McpConnectionID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.JSONScanner(&result__.ToolFilter)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "agent_version_id":
				targets__[i__] = cvt__1

			case "mcp_connection_id":
				targets__[i__] = cvt__2

			case "tool_filter":
				targets__[i__] = cvt__3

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

func (q *generatedMcpConnectionAgentAssociationQueries) SetMcpConnectionAgentAssociationToolFilter(ctx context.Context, id McpConnectionAgentAssociationID, params *SetMcpConnectionToolFilterInput) error {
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

	sqlText__ += "UPDATE mcp_connection_agent_association "
	sqlText__ += "SET tool_filter = "
	sqlText__ += vars__.CreatePlaceholder("tool_filter", converters.JSONValuer(params.ToolFilter))
	sqlText__ += " "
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

func (q *generatedMcpConnectionAgentAssociationQueries) copyLatestAgentVersion(ctx context.Context, agentID AgentID) (*AgentVersion, error) {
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

	sqlText__ += "INSERT INTO agent_version ( "
	sqlText__ += "agent_id, "
	sqlText__ += "is_latest, "
	sqlText__ += "ordinal, "
	sqlText__ += "identity, "
	sqlText__ += "task_instructions, "
	sqlText__ += "model_complexity, "
	sqlText__ += "input_message_type, "
	sqlText__ += "created_at "
	sqlText__ += ") SELECT "
	sqlText__ += "agent_id, "
	sqlText__ += "true, "
	sqlText__ += "(SELECT COALESCE(MAX(ordinal)+1, 0) FROM agent_version WHERE agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(agentID))
	sqlText__ += " "
	sqlText__ += ") , "
	sqlText__ += "identity, "
	sqlText__ += "task_instructions, "
	sqlText__ += "model_complexity, "
	sqlText__ += "input_message_type, "
	sqlText__ += "NOW() "
	sqlText__ += "FROM "
	sqlText__ += "agent_version "
	sqlText__ += "WHERE "
	sqlText__ += "agent_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_id", converters.EntityIDValuer(agentID))
	sqlText__ += " "
	sqlText__ += "AND is_latest = true "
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

func (q *generatedMcpConnectionAgentAssociationQueries) createMcpConnectionAgentAssociationForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, params *mcpConnectionAgentAssociationCreateParams) (*McpConnectionAgentAssociation, error) {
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

	sqlText__ += "INSERT INTO mcp_connection_agent_association ( "
	sqlText__ += "agent_version_id, "
	sqlText__ += "mcp_connection_id, "
	sqlText__ += "tool_filter, "
	sqlText__ += "created_at "
	sqlText__ += ") "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("mcp_connection_id", converters.EntityIDValuer(params.McpConnectionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tool_filter", converters.JSONValuer(params.ToolFilter))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING agent_version_id, mcp_connection_id, created_at; "

	var result__ McpConnectionAgentAssociation

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.AgentVersionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.McpConnectionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.JSONScanner(&result__.ToolFilter)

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

				case "agent_version_id":
					targets__[i__] = cvt__1

				case "mcp_connection_id":
					targets__[i__] = cvt__2

				case "tool_filter":
					targets__[i__] = cvt__3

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

func (q *generatedMcpConnectionAgentAssociationQueries) deleteMcpConnectionAgentAssociationForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, mcpConnectionID McpConnectionID) error {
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

	sqlText__ += "DELETE FROM mcp_connection_agent_association "
	sqlText__ += "WHERE agent_version_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "AND mcp_connection_id = "
	sqlText__ += vars__.CreatePlaceholder("mcp_connection_id", converters.EntityIDValuer(mcpConnectionID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
