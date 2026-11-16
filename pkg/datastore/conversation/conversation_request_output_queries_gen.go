// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type ConversationRequestOutputQueries struct {
	*generatedConversationRequestOutputQueries
}

func NewConversationRequestOutputQueries(db modelg.DB) ConversationRequestOutputQueries {
	return ConversationRequestOutputQueries{&generatedConversationRequestOutputQueries{db}}
}

type generatedConversationRequestOutputQueries struct {
	db modelg.DB
}

func (q *generatedConversationRequestOutputQueries) getDb() modelg.DB {
	return q.db
}

var _ conversationRequestOutputQueries = (*generatedConversationRequestOutputQueries)(nil)

func (q *generatedConversationRequestOutputQueries) CreateConversationRequestOutput(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, itemType conversation.RequestOutputType, data serializable.Value, resumeToken serializable.Value, inReplyTo optional.Optional[ConversationRequestOutputID]) (*ConversationRequestOutput, error) {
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

	sqlText__ += "INSERT INTO conversation_request_output ( "
	sqlText__ += "request_id, "
	sqlText__ += "item_type, "
	sqlText__ += "data, "
	sqlText__ += "resume_token, "
	sqlText__ += "in_reply_to, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("item_type", itemType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("data", converters.SerializableValueValuer(data))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("resume_token", converters.SerializableValueValuer(resumeToken))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("in_reply_to", converters.OptionalValuer(inReplyTo, func(src__ ConversationRequestOutputID) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ ConversationRequestOutput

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

	cvt__4 := converters.SerializableValueScanner(&result__.ResumeToken)

	cvt__5 := converters.OptionalScanner(&result__.InReplyTo, func(dst__ *ConversationRequestOutputID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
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

				case "request_id":
					targets__[i__] = cvt__1

				case "item_type":
					targets__[i__] = &result__.ItemType

				case "data":
					targets__[i__] = cvt__3

				case "resume_token":
					targets__[i__] = cvt__4

				case "in_reply_to":
					targets__[i__] = cvt__5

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

func (q *generatedConversationRequestOutputQueries) FindConversationRequestOutput(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, outputID ConversationRequestOutputID) (*ConversationRequestOutput, error) {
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
	sqlText__ += "FROM conversation_request_output "
	sqlText__ += "WHERE request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += "AND id = "
	sqlText__ += vars__.CreatePlaceholder("output_id", converters.EntityIDValuer(outputID))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ ConversationRequestOutput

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

	cvt__4 := converters.SerializableValueScanner(&result__.ResumeToken)

	cvt__5 := converters.OptionalScanner(&result__.InReplyTo, func(dst__ *ConversationRequestOutputID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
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

				case "request_id":
					targets__[i__] = cvt__1

				case "item_type":
					targets__[i__] = &result__.ItemType

				case "data":
					targets__[i__] = cvt__3

				case "resume_token":
					targets__[i__] = cvt__4

				case "in_reply_to":
					targets__[i__] = cvt__5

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

func (q *generatedConversationRequestOutputQueries) FindConversationRequestOutputsForRequestID(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, afterID ConversationRequestOutputID) ([]*ConversationRequestOutput, error) {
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
	sqlText__ += "FROM conversation_request_output "
	sqlText__ += "WHERE request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += "AND id > "
	sqlText__ += vars__.CreatePlaceholder("after_id", converters.EntityIDValuer(afterID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationRequestOutput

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

		var result__ ConversationRequestOutput

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.RequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.SerializableValueScanner(&result__.Data)

		cvt__4 := converters.SerializableValueScanner(&result__.ResumeToken)

		cvt__5 := converters.OptionalScanner(&result__.InReplyTo, func(dst__ *ConversationRequestOutputID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "request_id":
				targets__[i__] = cvt__1

			case "item_type":
				targets__[i__] = &result__.ItemType

			case "data":
				targets__[i__] = cvt__3

			case "resume_token":
				targets__[i__] = cvt__4

			case "in_reply_to":
				targets__[i__] = cvt__5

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

func (q *generatedConversationRequestOutputQueries) FindLatestConversationRequestOutput(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID) (*ConversationRequestOutput, error) {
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
	sqlText__ += "FROM conversation_request_output "
	sqlText__ += "WHERE request_id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id DESC "
	sqlText__ += "LIMIT 1; "

	var result__ ConversationRequestOutput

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

	cvt__4 := converters.SerializableValueScanner(&result__.ResumeToken)

	cvt__5 := converters.OptionalScanner(&result__.InReplyTo, func(dst__ *ConversationRequestOutputID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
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

				case "request_id":
					targets__[i__] = cvt__1

				case "item_type":
					targets__[i__] = &result__.ItemType

				case "data":
					targets__[i__] = cvt__3

				case "resume_token":
					targets__[i__] = cvt__4

				case "in_reply_to":
					targets__[i__] = cvt__5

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

func (q *generatedConversationRequestOutputQueries) findRequestStatusOutputs(ctx context.Context, requestIDs modelg.InValues, openTaskLimit int) ([]*ConversationRequestOutput, error) {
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

	sqlText__ += "WITH open_task AS ( "
	sqlText__ += "SELECT task.id, ROW_NUMBER() OVER (PARTITION BY task.request_id ORDER BY task.id) AS place "
	sqlText__ += "FROM conversation_request_output task "
	sqlText__ += "WHERE task.request_id IN ( "
	sqlText__ += collectErr__(requestIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "AND task.item_type = 'task' "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM conversation_request_output reply "
	sqlText__ += "WHERE reply.request_id = task.request_id "
	sqlText__ += "AND reply.in_reply_to = task.id "
	sqlText__ += "AND reply.item_type = 'task_response' "
	sqlText__ += ") "
	sqlText__ += ") "
	sqlText__ += "SELECT * FROM conversation_request_output "
	sqlText__ += "WHERE request_id IN ( "
	sqlText__ += collectErr__(requestIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") "
	sqlText__ += "AND ( "
	sqlText__ += "item_type IN ( 'response' , 'error' , 'cancelled' ) "
	sqlText__ += "OR id IN (SELECT id FROM open_task WHERE place <= "
	sqlText__ += vars__.CreatePlaceholder("open_task_limit", openTaskLimit)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += ") "
	sqlText__ += "ORDER BY id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationRequestOutput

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

		var result__ ConversationRequestOutput

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.RequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.SerializableValueScanner(&result__.Data)

		cvt__4 := converters.SerializableValueScanner(&result__.ResumeToken)

		cvt__5 := converters.OptionalScanner(&result__.InReplyTo, func(dst__ *ConversationRequestOutputID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "request_id":
				targets__[i__] = cvt__1

			case "item_type":
				targets__[i__] = &result__.ItemType

			case "data":
				targets__[i__] = cvt__3

			case "resume_token":
				targets__[i__] = cvt__4

			case "in_reply_to":
				targets__[i__] = cvt__5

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
