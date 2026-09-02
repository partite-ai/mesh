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

type ConversationArtifactQueries struct {
	*generatedConversationArtifactQueries
}

func NewConversationArtifactQueries(db modelg.DB) ConversationArtifactQueries {
	return ConversationArtifactQueries{&generatedConversationArtifactQueries{db}}
}

type generatedConversationArtifactQueries struct {
	db modelg.DB
}

func (q *generatedConversationArtifactQueries) getDb() modelg.DB {
	return q.db
}

var _ conversationArtifactQueries = (*generatedConversationArtifactQueries)(nil)

func (q *generatedConversationArtifactQueries) CreateConversationArtifact(ctx context.Context, params *ConversationArtifactCreateParams) (*ConversationArtifact, error) {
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
	sqlText__ += "conversation_artifact( "
	sqlText__ += "conversation_id, "
	sqlText__ += "url, "
	sqlText__ += "mime_type, "
	sqlText__ += "prompt_instructions, "
	sqlText__ += "metadata, "
	sqlText__ += "operations, "
	sqlText__ += "handle_id, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(params.ConversationID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("url", params.URL)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("mime_type", params.MimeType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("prompt_instructions", params.PromptInstructions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("metadata", converters.SerializableValueValuer(params.Metadata))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("operations", converters.JSONValuer(params.Operations))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "partite_gen_random_id(), "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT(conversation_id, url) DO UPDATE SET "
	sqlText__ += "mime_type = "
	sqlText__ += vars__.CreatePlaceholder("mime_type", params.MimeType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "prompt_instructions = "
	sqlText__ += vars__.CreatePlaceholder("prompt_instructions", params.PromptInstructions)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "metadata = "
	sqlText__ += vars__.CreatePlaceholder("metadata", converters.SerializableValueValuer(params.Metadata))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "operations = "
	sqlText__ += vars__.CreatePlaceholder("operations", converters.JSONValuer(params.Operations))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "RETURNING *; "

	var result__ ConversationArtifact

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.SerializableValueScanner(&result__.Metadata)

	cvt__7 := converters.JSONScanner(&result__.Operations)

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

				case "handle_id":
					targets__[i__] = &result__.HandleID

				case "conversation_id":
					targets__[i__] = cvt__2

				case "url":
					targets__[i__] = &result__.URL

				case "mime_type":
					targets__[i__] = &result__.MimeType

				case "prompt_instructions":
					targets__[i__] = &result__.PromptInstructions

				case "metadata":
					targets__[i__] = cvt__6

				case "operations":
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

func (q *generatedConversationArtifactQueries) DeleteConversationArtifactByHandleID(ctx context.Context, conversationID ConversationID, handleID string) error {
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

	sqlText__ += "DELETE FROM conversation_artifact "
	sqlText__ += "WHERE "
	sqlText__ += "conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "AND handle_id = "
	sqlText__ += vars__.CreatePlaceholder("handle_id", handleID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedConversationArtifactQueries) FindConversationArtifactsByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationArtifact, error) {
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
	sqlText__ += "FROM conversation_artifact "
	sqlText__ += "WHERE "
	sqlText__ += "conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationArtifact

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

		var result__ ConversationArtifact

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.SerializableValueScanner(&result__.Metadata)

		cvt__7 := converters.JSONScanner(&result__.Operations)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "handle_id":
				targets__[i__] = &result__.HandleID

			case "conversation_id":
				targets__[i__] = cvt__2

			case "url":
				targets__[i__] = &result__.URL

			case "mime_type":
				targets__[i__] = &result__.MimeType

			case "prompt_instructions":
				targets__[i__] = &result__.PromptInstructions

			case "metadata":
				targets__[i__] = cvt__6

			case "operations":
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
