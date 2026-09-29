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
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"strings"
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type McpConnectionQueries struct {
	*generatedMcpConnectionQueries
}

func NewMcpConnectionQueries(db modelg.DB) McpConnectionQueries {
	return McpConnectionQueries{&generatedMcpConnectionQueries{db}}
}

type generatedMcpConnectionQueries struct {
	db modelg.DB
}

func (q *generatedMcpConnectionQueries) getDb() modelg.DB {
	return q.db
}

var _ mcpConnectionQueries = (*generatedMcpConnectionQueries)(nil)

func (q *generatedMcpConnectionQueries) DeleteMcpConnection(ctx context.Context, id McpConnectionID) error {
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

	sqlText__ += "DELETE FROM mcp_connection "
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

func (q *generatedMcpConnectionQueries) FindAllMcpConnectionsCount(ctx context.Context, query optional.Optional[string]) (int, error) {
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

	sqlText__ += "SELECT COUNT(*) FROM mcp_connection "
	if query.IsSet() {
		sqlText__ += "WHERE "
		sqlText__ += "id IN ( "
		sqlText__ += "SELECT rowid FROM mcp_connection_search(partite_search_query( "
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

func (q *generatedMcpConnectionQueries) GetConnectionAgentCount(ctx context.Context, mcpConnectionID McpConnectionID) (int, error) {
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
	sqlText__ += "FROM mcp_connection_agent_association "
	sqlText__ += "INNER JOIN agent_version ON mcp_connection_agent_association.agent_version_id = agent_version.id "
	sqlText__ += "INNER JOIN agent ON agent_version.agent_id = agent.id "
	sqlText__ += "WHERE mcp_connection_id = "
	sqlText__ += vars__.CreatePlaceholder("mcp_connection_id", converters.EntityIDValuer(mcpConnectionID))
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

func (q *generatedMcpConnectionQueries) GetMcpConnectionBasicCredentials(ctx context.Context, connectionID McpConnectionID) (*McpConnectionBasicCredentials, error) {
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
	sqlText__ += "\"user\" , "
	sqlText__ += "password "
	sqlText__ += "FROM mcp_connection_basic_credentials "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ McpConnectionBasicCredentials

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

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

				case "user":
					targets__[i__] = &result__.User

				case "password":
					targets__[i__] = &result__.Password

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

func (q *generatedMcpConnectionQueries) GetMcpConnectionHeaderCredentials(ctx context.Context, connectionID McpConnectionID) (*McpConnectionHeaderCredentials, error) {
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
	sqlText__ += "name, "
	sqlText__ += "value "
	sqlText__ += "FROM mcp_connection_header_credentials "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ McpConnectionHeaderCredentials

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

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

				case "name":
					targets__[i__] = &result__.Name

				case "value":
					targets__[i__] = &result__.Value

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

func (q *generatedMcpConnectionQueries) GetMcpConnectionOAuthClient(ctx context.Context, connectionID McpConnectionID) (*McpConnectionOAuthClient, error) {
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
	sqlText__ += "client_id, "
	sqlText__ += "client_secret, "
	sqlText__ += "client_expiry, "
	sqlText__ += "scopes, "
	sqlText__ += "token_url "
	sqlText__ += "FROM mcp_connection_oauth_client "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ McpConnectionOAuthClient

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.JSONScanner(&result__.Scopes)

	cvt__4 := converters.OptionalScanner(&result__.ClientExpiry, func(dst__ *time.Time) sql.Scanner {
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

				case "scopes":
					targets__[i__] = cvt__0

				case "token_url":
					targets__[i__] = &result__.TokenURL

				case "client_id":
					targets__[i__] = &result__.ClientID

				case "client_secret":
					targets__[i__] = &result__.ClientSecret

				case "client_expiry":
					targets__[i__] = cvt__4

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

func (q *generatedMcpConnectionQueries) GetMcpConnectionOAuthTokens(ctx context.Context, connectionID McpConnectionID) (*McpConnectionOAuthTokens, error) {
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
	sqlText__ += "access_token, "
	sqlText__ += "refresh_token, "
	sqlText__ += "access_token_expiry "
	sqlText__ += "FROM mcp_connection_oauth_tokens "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ McpConnectionOAuthTokens

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__2 := converters.OptionalScanner(&result__.AccessTokenExpiry, func(dst__ *time.Time) sql.Scanner {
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

				case "access_token":
					targets__[i__] = &result__.AccessToken

				case "refresh_token":
					targets__[i__] = &result__.RefreshToken

				case "access_token_expiry":
					targets__[i__] = cvt__2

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

func (q *generatedMcpConnectionQueries) SetMcpConnectionBasicCredentials(ctx context.Context, connectionID McpConnectionID, params *McpConnectionBasicCredentials) error {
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

	sqlText__ += "INSERT INTO mcp_connection_basic_credentials ( "
	sqlText__ += "connection_id, "
	sqlText__ += "\"user\" , "
	sqlText__ += "password "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("user", params.User)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("password", params.Password)
	sqlText__ += " "
	sqlText__ += ") ON CONFLICT (connection_id) DO UPDATE SET "
	sqlText__ += "\"user\" = "
	sqlText__ += vars__.CreatePlaceholder("user", params.User)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "password = "
	sqlText__ += vars__.CreatePlaceholder("password", params.Password)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpConnectionQueries) SetMcpConnectionHeaderCredentials(ctx context.Context, connectionID McpConnectionID, params *McpConnectionHeaderCredentials) error {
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

	sqlText__ += "INSERT INTO mcp_connection_header_credentials ( "
	sqlText__ += "connection_id, "
	sqlText__ += "name, "
	sqlText__ += "value "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("value", params.Value)
	sqlText__ += " "
	sqlText__ += ") ON CONFLICT (connection_id) DO UPDATE SET "
	sqlText__ += "name = "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "value = "
	sqlText__ += vars__.CreatePlaceholder("value", params.Value)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpConnectionQueries) SetMcpConnectionOAuthClient(ctx context.Context, connectionID McpConnectionID, params *McpConnectionOAuthClient) error {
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

	sqlText__ += "INSERT INTO mcp_connection_oauth_client ( "
	sqlText__ += "connection_id, "
	sqlText__ += "client_id, "
	sqlText__ += "client_secret, "
	sqlText__ += "client_expiry, "
	sqlText__ += "scopes, "
	sqlText__ += "token_url "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("client_id", params.ClientID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("client_secret", params.ClientSecret)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("client_expiry", converters.OptionalValuer(params.ClientExpiry, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("scopes", converters.JSONValuer(params.Scopes))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("token_url", params.TokenURL)
	sqlText__ += " "
	sqlText__ += ") ON CONFLICT (connection_id) DO UPDATE SET "
	sqlText__ += "client_id = "
	sqlText__ += vars__.CreatePlaceholder("client_id", params.ClientID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "client_secret = "
	sqlText__ += vars__.CreatePlaceholder("client_secret", params.ClientSecret)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "client_expiry = "
	sqlText__ += vars__.CreatePlaceholder("client_expiry", converters.OptionalValuer(params.ClientExpiry, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "scopes = "
	sqlText__ += vars__.CreatePlaceholder("scopes", converters.JSONValuer(params.Scopes))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "token_url = "
	sqlText__ += vars__.CreatePlaceholder("token_url", params.TokenURL)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpConnectionQueries) SetMcpConnectionOAuthTokens(ctx context.Context, connectionID McpConnectionID, params *McpConnectionOAuthTokens) error {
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

	sqlText__ += "INSERT INTO mcp_connection_oauth_tokens ( "
	sqlText__ += "connection_id, "
	sqlText__ += "access_token, "
	sqlText__ += "refresh_token, "
	sqlText__ += "access_token_expiry "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("access_token", params.AccessToken)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("refresh_token", params.RefreshToken)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("access_token_expiry", converters.OptionalValuer(params.AccessTokenExpiry, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ") ON CONFLICT (connection_id) DO UPDATE SET "
	sqlText__ += "access_token = "
	sqlText__ += vars__.CreatePlaceholder("access_token", params.AccessToken)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "refresh_token = "
	sqlText__ += vars__.CreatePlaceholder("refresh_token", params.RefreshToken)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "access_token_expiry = "
	sqlText__ += vars__.CreatePlaceholder("access_token_expiry", converters.OptionalValuer(params.AccessTokenExpiry, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpConnectionQueries) createMcpConnection(ctx context.Context, name string, transport string) (*mcpConnectionCreateResult, error) {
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

	sqlText__ += "INSERT INTO mcp_connection ( "
	sqlText__ += "name, "
	sqlText__ += "transport, "
	sqlText__ += "updated_at, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("transport", transport)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING id, created_at, updated_at; "

	var result__ mcpConnectionCreateResult

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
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

func (q *generatedMcpConnectionQueries) createMcpConnectionHttpSettings(ctx context.Context, connectionID McpConnectionID, params *McpConnectionTransportHTTP) error {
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

	sqlText__ += "INSERT INTO mcp_connection_http_settings ( "
	sqlText__ += "connection_id, "
	sqlText__ += "url, "
	sqlText__ += "authentication_type, "
	sqlText__ += "headers "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("url", params.URL)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("authentication_type", params.AuthenticationType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("headers", converters.JSONValuer(params.Headers))
	sqlText__ += " "
	sqlText__ += ") ON CONFLICT (connection_id) DO UPDATE SET "
	sqlText__ += "url = "
	sqlText__ += vars__.CreatePlaceholder("url", params.URL)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "authentication_type = "
	sqlText__ += vars__.CreatePlaceholder("authentication_type", params.AuthenticationType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "headers = "
	sqlText__ += vars__.CreatePlaceholder("headers", converters.JSONValuer(params.Headers))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpConnectionQueries) createMcpConnectionStdioSettings(ctx context.Context, connectionID McpConnectionID, params *McpConnectionTransportStdio) error {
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

	sqlText__ += "INSERT INTO mcp_connection_stdio_settings ( "
	sqlText__ += "connection_id, "
	sqlText__ += "command, "
	sqlText__ += "arguments, "
	sqlText__ += "environment "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("connection_id", converters.EntityIDValuer(connectionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("command", params.Command)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("arguments", converters.JSONValuer(params.Arguments))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("environment", converters.JSONValuer(params.Environment))
	sqlText__ += " "
	sqlText__ += ") ON CONFLICT (connection_id) DO UPDATE SET "
	sqlText__ += "command = "
	sqlText__ += vars__.CreatePlaceholder("command", params.Command)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "arguments = "
	sqlText__ += vars__.CreatePlaceholder("arguments", converters.JSONValuer(params.Arguments))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "environment = "
	sqlText__ += vars__.CreatePlaceholder("environment", converters.JSONValuer(params.Environment))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpConnectionQueries) findAllMcpConnections(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn]) (common.PagedRowSet[mcpConnectionDBState, string], error) {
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
	sqlText__ += "mcp_connection.id AS id, "
	sqlText__ += "mcp_connection.name AS name, "
	sqlText__ += "mcp_connection.transport AS transport, "
	sqlText__ += "mcp_connection.created_at AS created_at, "
	sqlText__ += "mcp_connection.updated_at AS updated_at, "
	sqlText__ += "mcp_connection_http_settings.url AS http_url, "
	sqlText__ += "mcp_connection_http_settings.authentication_type AS http_authentication_type, "
	sqlText__ += "mcp_connection_http_settings.headers AS http_headers, "
	sqlText__ += "mcp_connection_stdio_settings.command AS stdio_command, "
	sqlText__ += "mcp_connection_stdio_settings.arguments AS stdio_arguments, "
	sqlText__ += "mcp_connection_stdio_settings.environment AS stdio_environment, "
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
	sqlText__ += "mcp_connection "
	sqlText__ += "LEFT JOIN mcp_connection_http_settings ON mcp_connection.id = mcp_connection_http_settings.connection_id "
	sqlText__ += "LEFT JOIN mcp_connection_stdio_settings ON mcp_connection.id = mcp_connection_stdio_settings.connection_id "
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
			sqlText__ += "mcp_connection.id IN ( "
			sqlText__ += "SELECT rowid FROM mcp_connection_search(partite_search_query( "
			sqlText__ += vars__.CreatePlaceholder("query", converters.OptionalValuer(page.Query, func(src__ string) driver.Valuer {
				return basicValuer{src: src__}
			}))
			sqlText__ += " "
			sqlText__ += ") ) "
			sqlText__ += ") "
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

	var allRows__ []*common.PagedRow[mcpConnectionDBState, string]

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

		var result__ common.PagedRow[mcpConnectionDBState, string]

		cvt__3 := converters.EntityIDScanner(&result__.Row.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.OptionalScanner(&result__.Row.HttpUrl, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.OptionalScanner(&result__.Row.HttpAuthenticationType, func(dst__ *McpConnectionAuthenticationType) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.JSONScanner(&result__.Row.HttpHeaders)

		cvt__11 := converters.OptionalScanner(&result__.Row.StdioCommand, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.JSONScanner(&result__.Row.StdioArguments)

		cvt__13 := converters.JSONScanner(&result__.Row.StdioEnvironment)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__3

			case "name":
				targets__[i__] = &result__.Row.Name

			case "transport":
				targets__[i__] = &result__.Row.Transport

			case "created_at":
				targets__[i__] = &result__.Row.CreatedAt

			case "updated_at":
				targets__[i__] = &result__.Row.UpdatedAt

			case "http_url":
				targets__[i__] = cvt__8

			case "http_authentication_type":
				targets__[i__] = cvt__9

			case "http_headers":
				targets__[i__] = cvt__10

			case "stdio_command":
				targets__[i__] = cvt__11

			case "stdio_arguments":
				targets__[i__] = cvt__12

			case "stdio_environment":
				targets__[i__] = cvt__13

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

func (q *generatedMcpConnectionQueries) getMcpConnectionByID(ctx context.Context, id McpConnectionID) (*mcpConnectionDBState, error) {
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
	sqlText__ += "mcp_connection.id AS id, "
	sqlText__ += "mcp_connection.name AS name, "
	sqlText__ += "mcp_connection.transport AS transport, "
	sqlText__ += "mcp_connection.created_at AS created_at, "
	sqlText__ += "mcp_connection.updated_at AS updated_at, "
	sqlText__ += "mcp_connection_http_settings.url AS http_url, "
	sqlText__ += "mcp_connection_http_settings.authentication_type AS http_authentication_type, "
	sqlText__ += "mcp_connection_http_settings.headers AS http_headers, "
	sqlText__ += "mcp_connection_stdio_settings.command AS stdio_command, "
	sqlText__ += "mcp_connection_stdio_settings.arguments AS stdio_arguments, "
	sqlText__ += "mcp_connection_stdio_settings.environment AS stdio_environment "
	sqlText__ += "FROM mcp_connection "
	sqlText__ += "LEFT JOIN mcp_connection_http_settings ON mcp_connection.id = mcp_connection_http_settings.connection_id "
	sqlText__ += "LEFT JOIN mcp_connection_stdio_settings ON mcp_connection.id = mcp_connection_stdio_settings.connection_id "
	sqlText__ += "WHERE mcp_connection.id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ mcpConnectionDBState

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.HttpUrl, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.HttpAuthenticationType, func(dst__ *McpConnectionAuthenticationType) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.JSONScanner(&result__.HttpHeaders)

	cvt__8 := converters.OptionalScanner(&result__.StdioCommand, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.JSONScanner(&result__.StdioArguments)

	cvt__10 := converters.JSONScanner(&result__.StdioEnvironment)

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

				case "transport":
					targets__[i__] = &result__.Transport

				case "created_at":
					targets__[i__] = &result__.CreatedAt

				case "updated_at":
					targets__[i__] = &result__.UpdatedAt

				case "http_url":
					targets__[i__] = cvt__5

				case "http_authentication_type":
					targets__[i__] = cvt__6

				case "http_headers":
					targets__[i__] = cvt__7

				case "stdio_command":
					targets__[i__] = cvt__8

				case "stdio_arguments":
					targets__[i__] = cvt__9

				case "stdio_environment":
					targets__[i__] = cvt__10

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

func (q *generatedMcpConnectionQueries) updateMcpConnection(ctx context.Context, id McpConnectionID, name optional.Optional[string], transport optional.Optional[string]) error {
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

	sqlText__ += "UPDATE mcp_connection "
	sqlText__ += "SET "
	sqlText__ += "updated_at = NOW() "
	if name.IsSet() {
		sqlText__ += ", name = "
		sqlText__ += vars__.CreatePlaceholder("name", converters.OptionalValuer(name, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if transport.IsSet() {
		sqlText__ += ", transport = "
		sqlText__ += vars__.CreatePlaceholder("transport", converters.OptionalValuer(transport, func(src__ string) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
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
