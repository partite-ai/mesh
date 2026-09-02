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
	"strings"
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type McpQueueRequestQueries struct {
	*generatedMcpQueueRequestQueries
}

func NewMcpQueueRequestQueries(db modelg.DB) McpQueueRequestQueries {
	return McpQueueRequestQueries{&generatedMcpQueueRequestQueries{db}}
}

type generatedMcpQueueRequestQueries struct {
	db modelg.DB
}

func (q *generatedMcpQueueRequestQueries) getDb() modelg.DB {
	return q.db
}

var _ mcpQueueRequestQueries = (*generatedMcpQueueRequestQueries)(nil)

func (q *generatedMcpQueueRequestQueries) CreateMcpQueueRequest(ctx context.Context, params *McpQueueRequestCreateParams) (*McpQueueRequest, error) {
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

	sqlText__ += "INSERT INTO mcp_queue_request ( "
	sqlText__ += "request_type, "
	sqlText__ += "connection_id, "
	sqlText__ += "request_id, "
	sqlText__ += "status, "
	sqlText__ += "message, "
	sqlText__ += "response_correlation_key, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("request_type", params.RequestType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("connection_id", params.ConnectionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.OptionalValuer(params.RequestID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("status", params.Status)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("message", converters.JSONValuer(params.Message))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("response_correlation_key", converters.SerializableValueValuer(params.ResponseCorrelationKey))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ McpQueueRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.OptionalScanner(&result__.RequestID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.JSONScanner(&result__.Message)

	cvt__6 := converters.SerializableValueScanner(&result__.ResponseCorrelationKey)

	cvt__7 := converters.JSONScanner(&result__.Response)

	cvt__8 := converters.OptionalScanner(&result__.RedeliverAt, func(dst__ *time.Time) sql.Scanner {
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

				case "request_type":
					targets__[i__] = &result__.RequestType

				case "connection_id":
					targets__[i__] = &result__.ConnectionID

				case "request_id":
					targets__[i__] = cvt__3

				case "status":
					targets__[i__] = &result__.Status

				case "message":
					targets__[i__] = cvt__5

				case "response_correlation_key":
					targets__[i__] = cvt__6

				case "response":
					targets__[i__] = cvt__7

				case "redeliver_at":
					targets__[i__] = cvt__8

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

func (q *generatedMcpQueueRequestQueries) DeliverAsyncResponse(ctx context.Context) (*GetQueueResponseResult, error) {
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
	sqlText__ += "SELECT id FROM mcp_queue_request "
	sqlText__ += "WHERE status = 3 "
	sqlText__ += "AND response_correlation_key IS NOT NULL "
	sqlText__ += "ORDER BY id ASC "
	sqlText__ += "LIMIT 1 "
	sqlText__ += ") "
	sqlText__ += "UPDATE mcp_queue_request "
	sqlText__ += "SET status = 2 "
	sqlText__ += "WHERE id = (SELECT id FROM selected_request) "
	sqlText__ += "RETURNING mcp_queue_request.response, "
	sqlText__ += "mcp_queue_request.response_correlation_key; "

	var result__ GetQueueResponseResult

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.JSONScanner(&result__.Response)

	cvt__1 := converters.SerializableValueScanner(&result__.ResponseCorrelationKey)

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

				case "response":
					targets__[i__] = cvt__0

				case "response_correlation_key":
					targets__[i__] = cvt__1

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

func (q *generatedMcpQueueRequestQueries) DeliverMcpQueueRequestForConnection(ctx context.Context, connectionID string, redeliverAt time.Time) (*DeliverMcpQueueRequestForConnectionResult, error) {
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
	sqlText__ += "SELECT id FROM mcp_queue_request "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", connectionID)
	sqlText__ += " "
	sqlText__ += "AND status = 0 "
	sqlText__ += "ORDER BY id ASC "
	sqlText__ += "LIMIT 1 "
	sqlText__ += ") "
	sqlText__ += "UPDATE mcp_queue_request "
	sqlText__ += "SET status = 1, "
	sqlText__ += "redeliver_at = "
	sqlText__ += vars__.CreatePlaceholder("redeliver_at", redeliverAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE id = (SELECT id FROM selected_request) "
	sqlText__ += "RETURNING mcp_queue_request.request_type, "
	sqlText__ += "mcp_queue_request.message; "

	var result__ DeliverMcpQueueRequestForConnectionResult

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__1 := converters.JSONScanner(&result__.Message)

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

				case "request_type":
					targets__[i__] = &result__.RequestType

				case "message":
					targets__[i__] = cvt__1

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

func (q *generatedMcpQueueRequestQueries) DeliverMcpQueueResponseForConnectionRequestID(ctx context.Context, params *DeliverMcpQueueResponseParams) error {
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

	sqlText__ += "UPDATE mcp_queue_request "
	sqlText__ += "SET status = CASE WHEN response_correlation_key IS NOT NULL THEN 3 ELSE 2 END, "
	sqlText__ += "response = "
	sqlText__ += vars__.CreatePlaceholder("response", converters.JSONValuer(params.Response))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", params.ConnectionID)
	sqlText__ += " "
	sqlText__ += "AND request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", params.RequestID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpQueueRequestQueries) GetIDForConnectionRequest(ctx context.Context, connectionID string, requestID string) (McpQueueRequestID, error) {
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

	sqlText__ += "SELECT id "
	sqlText__ += "FROM mcp_queue_request "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", connectionID)
	sqlText__ += " "
	sqlText__ += "AND request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", requestID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ McpQueueRequestID

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__ := converters.EntityIDScanner(&result__, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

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

func (q *generatedMcpQueueRequestQueries) GetQueueRequestResponse(ctx context.Context, connectionID string, requestID string) (*GetQueueResponseResult, error) {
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
	sqlText__ += "response, "
	sqlText__ += "response_correlation_key "
	sqlText__ += "FROM mcp_queue_request "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", connectionID)
	sqlText__ += " "
	sqlText__ += "AND request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", requestID)
	sqlText__ += " "
	sqlText__ += "AND status = 2; "

	var result__ GetQueueResponseResult

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.JSONScanner(&result__.Response)

	cvt__1 := converters.SerializableValueScanner(&result__.ResponseCorrelationKey)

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

				case "response":
					targets__[i__] = cvt__0

				case "response_correlation_key":
					targets__[i__] = cvt__1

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

func (q *generatedMcpQueueRequestQueries) UpdateMcpQueueRequestRedeliverAt(ctx context.Context, connectionID string, requestID string, redeliverAt time.Time) error {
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

	sqlText__ += "UPDATE mcp_queue_request "
	sqlText__ += "SET redeliver_at = "
	sqlText__ += vars__.CreatePlaceholder("redeliver_at", redeliverAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", connectionID)
	sqlText__ += " "
	sqlText__ += "AND request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", requestID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
