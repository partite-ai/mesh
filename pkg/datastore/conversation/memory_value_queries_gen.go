// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type MemoryValueQueries struct {
	*generatedMemoryValueQueries
}

func NewMemoryValueQueries(db modelg.DB) MemoryValueQueries {
	return MemoryValueQueries{&generatedMemoryValueQueries{db}}
}

type generatedMemoryValueQueries struct {
	db modelg.DB
}

func (q *generatedMemoryValueQueries) getDb() modelg.DB {
	return q.db
}

var _ memoryValueQueries = (*generatedMemoryValueQueries)(nil)

func (q *generatedMemoryValueQueries) ClearMemoryValueInConversation(ctx context.Context, conversationID ConversationID, scope memory.Scope, key string) error {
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

	sqlText__ += "UPDATE memory_value SET value = NULL WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "AND scope = "
	sqlText__ += vars__.CreatePlaceholder("scope", scope)
	sqlText__ += " "
	sqlText__ += "AND key = "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMemoryValueQueries) FindMemoryValueInConversation(ctx context.Context, conversationID ConversationID, scope memory.Scope, key string) (serializable.Value, error) {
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

	sqlText__ += "SELECT value FROM memory_value WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "AND scope = "
	sqlText__ += vars__.CreatePlaceholder("scope", scope)
	sqlText__ += " "
	sqlText__ += "AND key = "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ serializable.Value

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__ := converters.SerializableValueScanner(&result__)

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return result__, err__
		}

		if targets__ == nil {

			targets__ = []any{

				cvt__,
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return result__, err
		}
		return result__, nil
	}

	return result__, sql.ErrNoRows

}

func (q *generatedMemoryValueQueries) UpsertMemoryValue(ctx context.Context, memoryValue *MemoryValueCreateParams) error {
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

	sqlText__ += "INSERT INTO "
	sqlText__ += "memory_value(conversation_id, scope, key, value, created_at, updated_at) "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(memoryValue.ConversationID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scope", memoryValue.Scope)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("key", memoryValue.Key)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("value", converters.SerializableValueValuer(memoryValue.Value))
	sqlText__ += " "
	sqlText__ += ", NOW(), NOW()) "
	sqlText__ += "ON "
	sqlText__ += "CONFLICT (conversation_id, scope, key) "
	sqlText__ += "DO "
	sqlText__ += "UPDATE SET "
	sqlText__ += "value = excluded.value, "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE "
	sqlText__ += "memory_value.conversation_id = excluded.conversation_id AND "
	sqlText__ += "memory_value.scope = excluded.scope AND "
	sqlText__ += "memory_value.key = excluded.key; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
