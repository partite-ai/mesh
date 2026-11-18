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

func (q *generatedMcpQueueRequestQueries) ClaimMcpQueueRequest(ctx context.Context, connectionID string, criteria McpQueueTagCriteria, toolHashes McpQueueToolHashes, capabilities McpQueueCapabilities, receiptHandle string, redeliverAt time.Time) (*DeliverMcpQueueRequestForConnectionResult, error) {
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

	sqlText__ += "WITH selected AS ( "
	sqlText__ += "SELECT id FROM mcp_queue_request "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", connectionID)
	sqlText__ += " "
	sqlText__ += "AND status IN (0, 1) "
	sqlText__ += "AND (status = 0 OR (status = 1 AND redeliver_at IS NOT NULL AND redeliver_at < NOW())) "
	sqlText__ += "AND partite_json_array_contains(tags, "
	sqlText__ += vars__.CreatePlaceholder("criteria", criteria)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND (required_tool_hash IS NULL OR partite_json_array_has( "
	sqlText__ += vars__.CreatePlaceholder("tool_hashes", toolHashes)
	sqlText__ += " "
	sqlText__ += ", required_tool_hash)) "
	sqlText__ += "AND (required_capability IS NULL OR partite_json_array_has( "
	sqlText__ += vars__.CreatePlaceholder("capabilities", capabilities)
	sqlText__ += " "
	sqlText__ += ", required_capability)) "
	sqlText__ += "ORDER BY id ASC "
	sqlText__ += "LIMIT 1 "
	sqlText__ += ") "
	sqlText__ += "UPDATE mcp_queue_request "
	sqlText__ += "SET status = 1, "
	sqlText__ += "receipt_handle = "
	sqlText__ += vars__.CreatePlaceholder("receipt_handle", receiptHandle)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "redeliver_at = "
	sqlText__ += vars__.CreatePlaceholder("redeliver_at", redeliverAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE id = (SELECT id FROM selected) "
	sqlText__ += "AND (status = 0 OR (status = 1 AND redeliver_at IS NOT NULL AND redeliver_at < NOW())) "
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

func (q *generatedMcpQueueRequestQueries) CompleteMcpQueueRequest(ctx context.Context, params *CompleteMcpQueueRequestParams) (McpQueueRequestID, error) {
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
	sqlText__ += "receipt_handle = NULL, "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE receipt_handle = "
	sqlText__ += vars__.CreatePlaceholder("receipt_handle", params.ReceiptHandle)
	sqlText__ += " "
	sqlText__ += "RETURNING mcp_queue_request.id; "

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
	sqlText__ += "tags, "
	sqlText__ += "required_tool, "
	sqlText__ += "required_tool_hash, "
	sqlText__ += "required_capability, "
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
	sqlText__ += vars__.CreatePlaceholder("tags", converters.JSONValuer(params.Tags))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("required_tool", converters.OptionalValuer(params.RequiredTool, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("required_tool_hash", converters.OptionalValuer(params.RequiredToolHash, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("required_capability", converters.OptionalValuer(params.RequiredCapability, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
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

	cvt__6 := converters.JSONScanner(&result__.Tags)

	cvt__7 := converters.OptionalScanner(&result__.RequiredTool, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.RequiredToolHash, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.OptionalScanner(&result__.RequiredCapability, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.SerializableValueScanner(&result__.ResponseCorrelationKey)

	cvt__11 := converters.JSONScanner(&result__.Response)

	cvt__12 := converters.OptionalScanner(&result__.ReceiptHandle, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__13 := converters.OptionalScanner(&result__.RedeliverAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__15 := converters.OptionalScanner(&result__.ReplyRetryAt, func(dst__ *time.Time) sql.Scanner {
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

				case "tags":
					targets__[i__] = cvt__6

				case "required_tool":
					targets__[i__] = cvt__7

				case "required_tool_hash":
					targets__[i__] = cvt__8

				case "required_capability":
					targets__[i__] = cvt__9

				case "response_correlation_key":
					targets__[i__] = cvt__10

				case "response":
					targets__[i__] = cvt__11

				case "receipt_handle":
					targets__[i__] = cvt__12

				case "redeliver_at":
					targets__[i__] = cvt__13

				case "reply_attempts":
					targets__[i__] = &result__.ReplyAttempts

				case "reply_retry_at":
					targets__[i__] = cvt__15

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

func (q *generatedMcpQueueRequestQueries) DeleteMcpQueueRequest(ctx context.Context, connectionID string, requestID string) error {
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

	sqlText__ += "DELETE FROM mcp_queue_request "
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

func (q *generatedMcpQueueRequestQueries) DeleteUnreadMcpQueueResponses(ctx context.Context, answeredBefore time.Time) ([]McpQueueRequestID, error) {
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

	sqlText__ += "DELETE FROM mcp_queue_request "
	sqlText__ += "WHERE id IN ( "
	sqlText__ += "SELECT id FROM mcp_queue_request "
	sqlText__ += "WHERE status = 2 "
	sqlText__ += "AND updated_at < "
	sqlText__ += vars__.CreatePlaceholder("answered_before", answeredBefore)
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC "
	sqlText__ += "LIMIT 1000 "
	sqlText__ += ") "
	sqlText__ += "RETURNING mcp_queue_request.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []McpQueueRequestID

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		var result__ McpQueueRequestID

		cvt__ := converters.EntityIDScanner(&result__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		targets__ = []any{

			cvt__,
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, result__)

	}

	return allRows__, nil

}

func (q *generatedMcpQueueRequestQueries) ExtendMcpQueueRequestLease(ctx context.Context, receiptHandle string, redeliverAt time.Time) (McpQueueRequestID, error) {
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
	sqlText__ += "WHERE receipt_handle = "
	sqlText__ += vars__.CreatePlaceholder("receipt_handle", receiptHandle)
	sqlText__ += " "
	sqlText__ += "RETURNING mcp_queue_request.id; "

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

func (q *generatedMcpQueueRequestQueries) FailMcpQueueRequest(ctx context.Context, params *FailMcpQueueRequestParams) (McpQueueRequestID, error) {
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
	sqlText__ += "receipt_handle = NULL, "
	sqlText__ += "redeliver_at = NULL, "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(params.ID))
	sqlText__ += " "
	sqlText__ += "AND (status = 0 OR (status = 1 AND redeliver_at IS NOT NULL AND redeliver_at < NOW())) "
	sqlText__ += "RETURNING mcp_queue_request.id; "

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

func (q *generatedMcpQueueRequestQueries) FindStalledMcpQueueRequests(ctx context.Context, stalledBefore time.Time, after McpQueueRequestID) ([]*StalledMcpQueueRequest, error) {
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

	sqlText__ += "SELECT id, "
	sqlText__ += "connection_id, "
	sqlText__ += "request_id, "
	sqlText__ += "tags, "
	sqlText__ += "required_tool, "
	sqlText__ += "required_tool_hash, "
	sqlText__ += "required_capability, "
	sqlText__ += "created_at "
	sqlText__ += "FROM mcp_queue_request "
	sqlText__ += "WHERE status IN (0, 1) "
	sqlText__ += "AND (status = 0 OR (redeliver_at IS NOT NULL AND redeliver_at < NOW())) "
	sqlText__ += "AND (required_tool_hash IS NOT NULL OR required_capability IS NOT NULL) "
	sqlText__ += "AND created_at < "
	sqlText__ += vars__.CreatePlaceholder("stalled_before", stalledBefore)
	sqlText__ += " "
	sqlText__ += "AND id > "
	sqlText__ += vars__.CreatePlaceholder("after", converters.EntityIDValuer(after))
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC "
	sqlText__ += "LIMIT 200; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*StalledMcpQueueRequest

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

		var result__ StalledMcpQueueRequest

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.OptionalScanner(&result__.RequestID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.JSONScanner(&result__.Tags)

		cvt__4 := converters.OptionalScanner(&result__.RequiredTool, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.RequiredToolHash, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.RequiredCapability, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "connection_id":
				targets__[i__] = &result__.ConnectionID

			case "request_id":
				targets__[i__] = cvt__2

			case "tags":
				targets__[i__] = cvt__3

			case "required_tool":
				targets__[i__] = cvt__4

			case "required_tool_hash":
				targets__[i__] = cvt__5

			case "required_capability":
				targets__[i__] = cvt__6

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

func (q *generatedMcpQueueRequestQueries) LocateMcpQueueRequest(ctx context.Context, receiptHandle string) (*McpQueueRequest, error) {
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

	sqlText__ += "SELECT * "
	sqlText__ += "FROM mcp_queue_request "
	sqlText__ += "WHERE receipt_handle = "
	sqlText__ += vars__.CreatePlaceholder("receipt_handle", receiptHandle)
	sqlText__ += " "
	sqlText__ += "; "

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

	cvt__6 := converters.JSONScanner(&result__.Tags)

	cvt__7 := converters.OptionalScanner(&result__.RequiredTool, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.RequiredToolHash, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.OptionalScanner(&result__.RequiredCapability, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.SerializableValueScanner(&result__.ResponseCorrelationKey)

	cvt__11 := converters.JSONScanner(&result__.Response)

	cvt__12 := converters.OptionalScanner(&result__.ReceiptHandle, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__13 := converters.OptionalScanner(&result__.RedeliverAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__15 := converters.OptionalScanner(&result__.ReplyRetryAt, func(dst__ *time.Time) sql.Scanner {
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

				case "tags":
					targets__[i__] = cvt__6

				case "required_tool":
					targets__[i__] = cvt__7

				case "required_tool_hash":
					targets__[i__] = cvt__8

				case "required_capability":
					targets__[i__] = cvt__9

				case "response_correlation_key":
					targets__[i__] = cvt__10

				case "response":
					targets__[i__] = cvt__11

				case "receipt_handle":
					targets__[i__] = cvt__12

				case "redeliver_at":
					targets__[i__] = cvt__13

				case "reply_attempts":
					targets__[i__] = &result__.ReplyAttempts

				case "reply_retry_at":
					targets__[i__] = cvt__15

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

func (q *generatedMcpQueueRequestQueries) NextAsyncResponseRetry(ctx context.Context) (optional.Optional[time.Time], error) {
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

	sqlText__ += "SELECT MIN(reply_retry_at) "
	sqlText__ += "FROM mcp_queue_request "
	sqlText__ += "WHERE status = 3 "
	sqlText__ += "AND response_correlation_key IS NOT NULL "
	sqlText__ += "AND reply_retry_at IS NOT NULL; "

	var result__ optional.Optional[time.Time]

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__ := converters.OptionalScanner(&result__, func(dst__ *time.Time) sql.Scanner {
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

func (q *generatedMcpQueueRequestQueries) ReleaseMcpQueueRequest(ctx context.Context, receiptHandle string) (McpQueueRequestID, error) {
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
	sqlText__ += "SET status = 0, "
	sqlText__ += "receipt_handle = NULL, "
	sqlText__ += "redeliver_at = NULL, "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE receipt_handle = "
	sqlText__ += vars__.CreatePlaceholder("receipt_handle", receiptHandle)
	sqlText__ += " "
	sqlText__ += "RETURNING mcp_queue_request.id; "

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

func (q *generatedMcpQueueRequestQueries) RetryAsyncResponse(ctx context.Context, id McpQueueRequestID, retryAt time.Time) error {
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
	sqlText__ += "SET reply_attempts = reply_attempts + 1, "
	sqlText__ += "reply_retry_at = "
	sqlText__ += vars__.CreatePlaceholder("retry_at", retryAt)
	sqlText__ += " "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "AND status = 3; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpQueueRequestQueries) TakeDueAsyncResponse(ctx context.Context, now time.Time) (*ClaimedAsyncResponse, error) {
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
	sqlText__ += "AND (reply_retry_at IS NULL OR reply_retry_at <= "
	sqlText__ += vars__.CreatePlaceholder("now", now)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY id ASC "
	sqlText__ += "LIMIT 1 "
	sqlText__ += ") "
	sqlText__ += "DELETE FROM mcp_queue_request "
	sqlText__ += "WHERE id = (SELECT id FROM selected_request) "
	sqlText__ += "RETURNING mcp_queue_request.id, "
	sqlText__ += "mcp_queue_request.response, "
	sqlText__ += "mcp_queue_request.response_correlation_key, "
	sqlText__ += "mcp_queue_request.reply_attempts; "

	var result__ ClaimedAsyncResponse

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.JSONScanner(&result__.Response)

	cvt__2 := converters.SerializableValueScanner(&result__.ResponseCorrelationKey)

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

				case "response":
					targets__[i__] = cvt__1

				case "response_correlation_key":
					targets__[i__] = cvt__2

				case "reply_attempts":
					targets__[i__] = &result__.ReplyAttempts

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

func (q *generatedMcpQueueRequestQueries) TakeQueueRequestResponse(ctx context.Context, connectionID string, requestID string) (*GetQueueResponseResult, error) {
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

	sqlText__ += "DELETE FROM mcp_queue_request "
	sqlText__ += "WHERE connection_id = "
	sqlText__ += vars__.CreatePlaceholder("connection_id", connectionID)
	sqlText__ += " "
	sqlText__ += "AND request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", requestID)
	sqlText__ += " "
	sqlText__ += "AND status = 2 "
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
