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

type WebhookHandlerQueries struct {
	*generatedWebhookHandlerQueries
}

func NewWebhookHandlerQueries(db modelg.DB) WebhookHandlerQueries {
	return WebhookHandlerQueries{&generatedWebhookHandlerQueries{db}}
}

type generatedWebhookHandlerQueries struct {
	db modelg.DB
}

func (q *generatedWebhookHandlerQueries) getDb() modelg.DB {
	return q.db
}

var _ webhookHandlerQueries = (*generatedWebhookHandlerQueries)(nil)

func (q *generatedWebhookHandlerQueries) CreateWebhookHandler(ctx context.Context, params *WebhookHandlerCreateParams) error {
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

	sqlText__ += "INSERT INTO webhook_handler ( "
	sqlText__ += "webhook_destination_id, "
	sqlText__ += "type, "
	sqlText__ += "artifact_id, "
	sqlText__ += "config, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("webhook_destination_id", converters.EntityIDValuer(params.WebhookDestinationID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("type", params.Type)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("artifact_id", converters.EntityIDValuer(params.ArtifactID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("config", converters.JSONValuer(params.Config))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += "); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedWebhookHandlerQueries) DeleteWebhookHandlerByDestinationID(ctx context.Context, id WebhookDestinationID) error {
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

	sqlText__ += "DELETE FROM "
	sqlText__ += "webhook_handler "
	sqlText__ += "WHERE "
	sqlText__ += "webhook_destination_id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedWebhookHandlerQueries) FindWebhookHandlerByDestinationID(ctx context.Context, id WebhookDestinationID) (*WebhookHandler, error) {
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

	sqlText__ += "SELECT * FROM webhook_handler WHERE webhook_destination_id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ WebhookHandler

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.WebhookDestinationID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.EntityIDScanner(&result__.ArtifactID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.Config)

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

				case "webhook_destination_id":
					targets__[i__] = cvt__1

				case "type":
					targets__[i__] = &result__.Type

				case "artifact_id":
					targets__[i__] = cvt__3

				case "config":
					targets__[i__] = cvt__4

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

func (q *generatedWebhookHandlerQueries) UpdateWebhookHandlerByDestinationID(ctx context.Context, id WebhookDestinationID, params *WebhookHandlerUpdateParams) error {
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

	sqlText__ += "UPDATE webhook_handler SET "
	sqlText__ += "updated_at = NOW() "
	if params.Type.IsSet() {
		sqlText__ += ", type = "
		sqlText__ += vars__.CreatePlaceholder("type", converters.OptionalValuer(params.Type, func(src__ WebhookHandlerType) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	if params.Config.IsSet() {
		sqlText__ += ", config = "
		sqlText__ += vars__.CreatePlaceholder("config", converters.JSONValuer(params.Config))
		sqlText__ += " "
	}
	if params.ArtifactID.IsSet() {
		sqlText__ += ", artifact_id = "
		sqlText__ += vars__.CreatePlaceholder("artifact_id", converters.OptionalValuer(params.ArtifactID, func(src__ WebhookHandlerArtifactID) driver.Valuer {
			return converters.EntityIDValuer(src__)
		}))
		sqlText__ += " "
	}
	sqlText__ += "WHERE "
	sqlText__ += "webhook_destination_id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
