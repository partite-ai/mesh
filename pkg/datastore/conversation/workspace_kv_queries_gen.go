// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type WorkspaceKVQueries struct {
	*generatedWorkspaceKVQueries
}

func NewWorkspaceKVQueries(db modelg.DB) WorkspaceKVQueries {
	return WorkspaceKVQueries{&generatedWorkspaceKVQueries{db}}
}

type generatedWorkspaceKVQueries struct {
	db modelg.DB
}

func (q *generatedWorkspaceKVQueries) getDb() modelg.DB {
	return q.db
}

var _ workspaceKvQueries = (*generatedWorkspaceKVQueries)(nil)

func (q *generatedWorkspaceKVQueries) Delete(ctx context.Context, namespace string, key string) error {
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

	sqlText__ += "DELETE FROM workspace_kv "
	sqlText__ += "WHERE namespace = "
	sqlText__ += vars__.CreatePlaceholder("namespace", namespace)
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

func (q *generatedWorkspaceKVQueries) DeleteByConversationID(ctx context.Context, conversationID string) error {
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

	sqlText__ += "DELETE FROM workspace_kv "
	sqlText__ += "WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", conversationID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedWorkspaceKVQueries) DeleteGlobalByWorkspaceID(ctx context.Context, workspaceID string) error {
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

	sqlText__ += "DELETE FROM workspace_kv "
	sqlText__ += "WHERE workspace_id = "
	sqlText__ += vars__.CreatePlaceholder("workspace_id", workspaceID)
	sqlText__ += " "
	sqlText__ += "AND conversation_id IS NULL; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedWorkspaceKVQueries) Get(ctx context.Context, namespace string, key string) ([]byte, error) {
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

	sqlText__ += "SELECT value "
	sqlText__ += "FROM workspace_kv "
	sqlText__ += "WHERE namespace = "
	sqlText__ += vars__.CreatePlaceholder("namespace", namespace)
	sqlText__ += " "
	sqlText__ += "AND key = "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ []byte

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

func (q *generatedWorkspaceKVQueries) ListWithPrefix(ctx context.Context, namespace string, prefix string) ([]string, error) {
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

	sqlText__ += "SELECT key "
	sqlText__ += "FROM workspace_kv "
	sqlText__ += "WHERE namespace = "
	sqlText__ += vars__.CreatePlaceholder("namespace", namespace)
	sqlText__ += " "
	sqlText__ += "AND substr(key, 1, length( "
	sqlText__ += vars__.CreatePlaceholder("prefix", prefix)
	sqlText__ += " "
	sqlText__ += ") ) = "
	sqlText__ += vars__.CreatePlaceholder("prefix", prefix)
	sqlText__ += " "
	sqlText__ += "ORDER BY key; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []string

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		var result__ string

		targets__ = []any{

			&result__,
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, result__)

	}

	return allRows__, nil

}

func (q *generatedWorkspaceKVQueries) Upsert(ctx context.Context, namespace string, key string, value string, workspaceID string, conversationID optional.Optional[string]) error {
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

	sqlText__ += "INSERT INTO workspace_kv (namespace, key, value, workspace_id, conversation_id, updated_at) "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("namespace", namespace)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("key", key)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("workspace_id", workspaceID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.OptionalValuer(conversationID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", NOW()) "
	sqlText__ += "ON CONFLICT (namespace, key) DO UPDATE SET "
	sqlText__ += "value = "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW(); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
