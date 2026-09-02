// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type ConversationRequestAttachmentQueries struct {
	*generatedConversationRequestAttachmentQueries
}

func NewConversationRequestAttachmentQueries(db modelg.DB) ConversationRequestAttachmentQueries {
	return ConversationRequestAttachmentQueries{&generatedConversationRequestAttachmentQueries{db}}
}

type generatedConversationRequestAttachmentQueries struct {
	db modelg.DB
}

func (q *generatedConversationRequestAttachmentQueries) getDb() modelg.DB {
	return q.db
}

var _ conversationRequestAttachmentQueries = (*generatedConversationRequestAttachmentQueries)(nil)

func (q *generatedConversationRequestAttachmentQueries) CreateOrUpdateConversationRequestAttachment(ctx context.Context, requestID ConversationRequestID, attachmentID string, data serializable.Value) error {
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

	sqlText__ += "INSERT INTO conversation_request_attachment ( "
	sqlText__ += "request_id, "
	sqlText__ += "attachment_id, "
	sqlText__ += "data, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") "
	sqlText__ += "VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("attachment_id", attachmentID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("data", converters.SerializableValueValuer(data))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT (request_id, attachment_id) DO UPDATE SET "
	sqlText__ += "data = "
	sqlText__ += vars__.CreatePlaceholder("data", converters.SerializableValueValuer(data))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW(); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedConversationRequestAttachmentQueries) getConversationRequestAttachmentForUpdate(ctx context.Context, requestID ConversationRequestID, attachmentID string, forUpdate LockMode) (*ConversationRequestAttachment, error) {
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

	sqlText__ += "SELECT * FROM conversation_request_attachment "
	sqlText__ += "WHERE "
	sqlText__ += "request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += "AND attachment_id = "
	sqlText__ += vars__.CreatePlaceholder("attachment_id", attachmentID)
	sqlText__ += " "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return forUpdate.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "; "

	var result__ ConversationRequestAttachment

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.RequestID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.SerializableValueScanner(&result__.Data)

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

				case "request_id":
					targets__[i__] = cvt__1

				case "attachment_id":
					targets__[i__] = &result__.AttachmentID

				case "data":
					targets__[i__] = cvt__3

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
