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

type WebhookHandlerArtifactQueries struct {
	*generatedWebhookHandlerArtifactQueries
}

func NewWebhookHandlerArtifactQueries(db modelg.DB) WebhookHandlerArtifactQueries {
	return WebhookHandlerArtifactQueries{&generatedWebhookHandlerArtifactQueries{db}}
}

type generatedWebhookHandlerArtifactQueries struct {
	db modelg.DB
}

func (q *generatedWebhookHandlerArtifactQueries) getDb() modelg.DB {
	return q.db
}

var _ webhookHandlerArtifactQueries = (*generatedWebhookHandlerArtifactQueries)(nil)

func (q *generatedWebhookHandlerArtifactQueries) CreateWebhookHandlerArtifact(ctx context.Context, params *WebhookHandlerArtifactCreateParams) (*WebhookHandlerArtifact, error) {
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

	sqlText__ += "INSERT INTO webhook_handler_artifact ( "
	sqlText__ += "blob_id, "
	sqlText__ += "artifact_sha256, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("blob_id", converters.EntityIDValuer(params.BlobID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("artifact_sha256", params.ArtifactSHA256)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING id, blob_id, artifact_sha256, created_at; "

	var result__ WebhookHandlerArtifact

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.BlobID, func(dst__ *int64) sql.Scanner {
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

				case "blob_id":
					targets__[i__] = cvt__1

				case "artifact_sha256":
					targets__[i__] = &result__.ArtifactSHA256

				case "artifact_size":
					targets__[i__] = &result__.ArtifactSize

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

func (q *generatedWebhookHandlerArtifactQueries) DeleteWebhookHandlerArtifact(ctx context.Context, id WebhookHandlerArtifactID) error {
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

	sqlText__ += "DELETE FROM webhook_handler_artifact WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedWebhookHandlerArtifactQueries) GetWebhookHandlerArtifact(ctx context.Context, id WebhookHandlerArtifactID) (*WebhookHandlerArtifact, error) {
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
	sqlText__ += "webhook_handler_artifact.id, "
	sqlText__ += "webhook_handler_artifact.blob_id, "
	sqlText__ += "webhook_handler_artifact.artifact_sha256, "
	sqlText__ += "configuration_blob.size AS artifact_size, "
	sqlText__ += "webhook_handler_artifact.created_at "
	sqlText__ += "FROM webhook_handler_artifact "
	sqlText__ += "JOIN configuration_blob ON configuration_blob.id = webhook_handler_artifact.blob_id "
	sqlText__ += "WHERE webhook_handler_artifact.id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ WebhookHandlerArtifact

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.BlobID, func(dst__ *int64) sql.Scanner {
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

				case "blob_id":
					targets__[i__] = cvt__1

				case "artifact_sha256":
					targets__[i__] = &result__.ArtifactSHA256

				case "artifact_size":
					targets__[i__] = &result__.ArtifactSize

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
