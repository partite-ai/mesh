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

type WebhookHandlerCallQueries struct {
	*generatedWebhookHandlerCallQueries
}

func NewWebhookHandlerCallQueries(db modelg.DB) WebhookHandlerCallQueries {
	return WebhookHandlerCallQueries{&generatedWebhookHandlerCallQueries{db}}
}

type generatedWebhookHandlerCallQueries struct {
	db modelg.DB
}

func (q *generatedWebhookHandlerCallQueries) getDb() modelg.DB {
	return q.db
}

var _ webhookHandlerCallQueries = (*generatedWebhookHandlerCallQueries)(nil)

func (q *generatedWebhookHandlerCallQueries) CreateWebhookHandlerCall(ctx context.Context, params *WebhookHandlerCallCreateParams) error {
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

	sqlText__ += "INSERT INTO webhook_handler_call ( "
	sqlText__ += "webhook_destination_id, "
	sqlText__ += "outcome, "
	sqlText__ += "status, "
	sqlText__ += "message, "
	sqlText__ += "error, "
	sqlText__ += "output, "
	sqlText__ += "duration_ms, "
	sqlText__ += "request_method, "
	sqlText__ += "request_headers, "
	sqlText__ += "request_body, "
	sqlText__ += "request_body_size, "
	sqlText__ += "conversation_id, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("webhook_destination_id", converters.EntityIDValuer(params.WebhookDestinationID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("outcome", params.Outcome)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("status", params.Status)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("message", params.Message)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("error", params.Error)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("output", params.Output)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("duration_ms", params.DurationMs)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("request_method", params.RequestMethod)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("request_headers", params.RequestHeaders)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("request_body", params.RequestBody)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("request_body_size", params.RequestBodySize)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.OptionalValuer(params.ConversationID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedWebhookHandlerCallQueries) FindWebhookHandlerCallsByDestinationID(ctx context.Context, id WebhookDestinationID) ([]*WebhookHandlerCall, error) {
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

	sqlText__ += "SELECT * FROM webhook_handler_call WHERE webhook_destination_id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "ORDER BY id DESC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*WebhookHandlerCall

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

		var result__ WebhookHandlerCall

		cvt__1 := converters.EntityIDScanner(&result__.WebhookDestinationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.OptionalScanner(&result__.ConversationID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = &result__.ID

			case "webhook_destination_id":
				targets__[i__] = cvt__1

			case "outcome":
				targets__[i__] = &result__.Outcome

			case "status":
				targets__[i__] = &result__.Status

			case "message":
				targets__[i__] = &result__.Message

			case "error":
				targets__[i__] = &result__.Error

			case "output":
				targets__[i__] = &result__.Output

			case "duration_ms":
				targets__[i__] = &result__.DurationMs

			case "request_method":
				targets__[i__] = &result__.RequestMethod

			case "request_headers":
				targets__[i__] = &result__.RequestHeaders

			case "request_body":
				targets__[i__] = &result__.RequestBody

			case "request_body_size":
				targets__[i__] = &result__.RequestBodySize

			case "conversation_id":
				targets__[i__] = cvt__12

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
