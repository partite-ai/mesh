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

type MemorySlotQueries struct {
	*generatedMemorySlotQueries
}

func NewMemorySlotQueries(db modelg.DB) MemorySlotQueries {
	return MemorySlotQueries{&generatedMemorySlotQueries{db}}
}

type generatedMemorySlotQueries struct {
	db modelg.DB
}

func (q *generatedMemorySlotQueries) getDb() modelg.DB {
	return q.db
}

var _ memorySlotQueries = (*generatedMemorySlotQueries)(nil)

func (q *generatedMemorySlotQueries) GetMemorySlotsForAgentVersion(ctx context.Context, agentVersionID AgentVersionID) ([]*MemorySlot, error) {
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
	sqlText__ += "memory_slot "
	sqlText__ += "WHERE "
	sqlText__ += "agent_version_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*MemorySlot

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

		var result__ MemorySlot

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.AgentVersionID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.SerializableTypeScanner(&result__.MemoryType)

		cvt__6 := converters.OptionalScanner(&result__.CanRead, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.OptionalScanner(&result__.CanWrite, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "agent_version_id":
				targets__[i__] = cvt__1

			case "name":
				targets__[i__] = &result__.Name

			case "scope":
				targets__[i__] = &result__.Scope

			case "description":
				targets__[i__] = &result__.Description

			case "memory_type":
				targets__[i__] = cvt__5

			case "can_read":
				targets__[i__] = cvt__6

			case "can_write":
				targets__[i__] = cvt__7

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

func (q *generatedMemorySlotQueries) copyLatestAgentVersion(ctx context.Context, agentID AgentID) (*AgentVersion, error) {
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

func (q *generatedMemorySlotQueries) createMemorySlotForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, params *MemorySlotCreateParams) (*MemorySlot, error) {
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

	sqlText__ += "INSERT INTO memory_slot ( "
	sqlText__ += "agent_version_id, "
	sqlText__ += "name, "
	sqlText__ += "scope, "
	sqlText__ += "description, "
	sqlText__ += "memory_type, "
	sqlText__ += "can_read, "
	sqlText__ += "can_write, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope", params.Scope)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", params.Description)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("memory_type", converters.SerializableTypeValuer(params.MemoryType))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("can_read", converters.OptionalValuer(params.CanRead, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("can_write", converters.OptionalValuer(params.CanWrite, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ MemorySlot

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

	cvt__5 := converters.SerializableTypeScanner(&result__.MemoryType)

	cvt__6 := converters.OptionalScanner(&result__.CanRead, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.CanWrite, func(dst__ *string) sql.Scanner {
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

				case "agent_version_id":
					targets__[i__] = cvt__1

				case "name":
					targets__[i__] = &result__.Name

				case "scope":
					targets__[i__] = &result__.Scope

				case "description":
					targets__[i__] = &result__.Description

				case "memory_type":
					targets__[i__] = cvt__5

				case "can_read":
					targets__[i__] = cvt__6

				case "can_write":
					targets__[i__] = cvt__7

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

func (q *generatedMemorySlotQueries) deleteMemorySlotForAgentVersion(ctx context.Context, agentVersionID AgentVersionID, name string) error {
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

	sqlText__ += "DELETE FROM memory_slot "
	sqlText__ += "WHERE agent_version_id = "
	sqlText__ += vars__.CreatePlaceholder("agent_version_id", converters.EntityIDValuer(agentVersionID))
	sqlText__ += " "
	sqlText__ += "AND name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemorySlotQueries) updateMemorySlot(ctx context.Context, id MemorySlotID, params *MemorySlotCreateParams) (*MemorySlot, error) {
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

	sqlText__ += "UPDATE memory_slot "
	sqlText__ += "SET "
	sqlText__ += "name = "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "scope = "
	sqlText__ += vars__.CreatePlaceholder("scope", params.Scope)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "description = "
	sqlText__ += vars__.CreatePlaceholder("description", params.Description)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "memory_type = "
	sqlText__ += vars__.CreatePlaceholder("memory_type", converters.SerializableTypeValuer(params.MemoryType))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "can_read = "
	sqlText__ += vars__.CreatePlaceholder("can_read", converters.OptionalValuer(params.CanRead, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "can_write = "
	sqlText__ += vars__.CreatePlaceholder("can_write", converters.OptionalValuer(params.CanWrite, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE "
	sqlText__ += "id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ MemorySlot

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

	cvt__5 := converters.SerializableTypeScanner(&result__.MemoryType)

	cvt__6 := converters.OptionalScanner(&result__.CanRead, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.CanWrite, func(dst__ *string) sql.Scanner {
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

				case "agent_version_id":
					targets__[i__] = cvt__1

				case "name":
					targets__[i__] = &result__.Name

				case "scope":
					targets__[i__] = &result__.Scope

				case "description":
					targets__[i__] = &result__.Description

				case "memory_type":
					targets__[i__] = cvt__5

				case "can_read":
					targets__[i__] = cvt__6

				case "can_write":
					targets__[i__] = cvt__7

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
