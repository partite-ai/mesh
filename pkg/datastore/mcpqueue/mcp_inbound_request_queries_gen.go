// Generated source. DO NOT EDIT
package conversation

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

type McpInboundRequestQueries struct {
	*generatedMcpInboundRequestQueries
}

func NewMcpInboundRequestQueries(db modelg.DB) McpInboundRequestQueries {
	return McpInboundRequestQueries{&generatedMcpInboundRequestQueries{db}}
}

type generatedMcpInboundRequestQueries struct {
	db modelg.DB
}

func (q *generatedMcpInboundRequestQueries) getDb() modelg.DB {
	return q.db
}

var _ mcpInboundRequestQueries = (*generatedMcpInboundRequestQueries)(nil)

func (q *generatedMcpInboundRequestQueries) CreateMcpInboundRequest(ctx context.Context, params *McpInboundRequestCreateParams) (*McpInboundRequest, error) {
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

	sqlText__ += "INSERT INTO mcp_inbound_request ( "
	sqlText__ += "connection_id, "
	sqlText__ += "session_id, "
	sqlText__ += "message, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("connection_id", params.ConnectionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("session_id", params.SessionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("message", converters.JSONValuer(params.Message))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ McpInboundRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.JSONScanner(&result__.Message)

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

				case "connection_id":
					targets__[i__] = &result__.ConnectionID

				case "session_id":
					targets__[i__] = &result__.SessionID

				case "message":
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

func (q *generatedMcpInboundRequestQueries) DeliverMcpInboundRequestForConnection(ctx context.Context, connectionID string, sessionID string) (*DeliverMcpInboundRequestForConnectionResult, error) {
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

	sqlText__ += "WITH selected_request AS ( "
	sqlText__ += "SELECT id FROM mcp_inbound_request "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", connectionID)
	sqlText__ += " "
	sqlText__ += "AND session_id = "
	sqlText__ += vars__.CreatePlaceholder("session_id", sessionID)
	sqlText__ += " "
	sqlText__ += "ORDER BY created_at ASC "
	sqlText__ += "LIMIT 1 "
	sqlText__ += ") "
	sqlText__ += "DELETE FROM mcp_inbound_request "
	sqlText__ += "WHERE id = (SELECT id FROM selected_request) "
	sqlText__ += "RETURNING mcp_inbound_request.message; "

	var result__ DeliverMcpInboundRequestForConnectionResult

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.JSONScanner(&result__.Message)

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

				case "message":
					targets__[i__] = cvt__0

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
