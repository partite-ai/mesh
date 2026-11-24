// Generated source. DO NOT EDIT
package conversation

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/modelg"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type ConversationRequestQueries struct {
	*generatedConversationRequestQueries
}

func NewConversationRequestQueries(db modelg.DB) ConversationRequestQueries {
	return ConversationRequestQueries{&generatedConversationRequestQueries{db}}
}

type generatedConversationRequestQueries struct {
	db modelg.DB
}

func (q *generatedConversationRequestQueries) getDb() modelg.DB {
	return q.db
}

var _ conversationRequestQueries = (*generatedConversationRequestQueries)(nil)

func (q *generatedConversationRequestQueries) CreateConversationRequest(ctx context.Context, params *ConversationRequestCreateParams) (*ConversationRequest, error) {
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
	sqlText__ += "conversation_request(conversation_id, request, status, tags, created_at, updated_at) "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(params.ConversationID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("request", converters.SerializableValueValuer(params.Request))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("status", params.Status)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tags", converters.JSONValuer(params.Tags))
	sqlText__ += " "
	sqlText__ += ", NOW(), NOW()) RETURNING *; "

	var result__ ConversationRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.SerializableValueScanner(&result__.Request)

	cvt__4 := converters.JSONScanner(&result__.Tags)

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

				case "conversation_id":
					targets__[i__] = cvt__1

				case "request":
					targets__[i__] = cvt__2

				case "status":
					targets__[i__] = &result__.Status

				case "tags":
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

func (q *generatedConversationRequestQueries) FindConversationRequestsAfter(ctx context.Context, conversationID ConversationID, afterID ConversationRequestID, limit int) ([]*ConversationRequest, error) {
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

	sqlText__ += "SELECT * FROM conversation_request "
	sqlText__ += "WHERE id IN ( "
	sqlText__ += "SELECT id FROM conversation_request "
	sqlText__ += "WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "AND id > "
	sqlText__ += vars__.CreatePlaceholder("after_id", converters.EntityIDValuer(afterID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationRequest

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

		var result__ ConversationRequest

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.SerializableValueScanner(&result__.Request)

		cvt__4 := converters.JSONScanner(&result__.Tags)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "conversation_id":
				targets__[i__] = cvt__1

			case "request":
				targets__[i__] = cvt__2

			case "status":
				targets__[i__] = &result__.Status

			case "tags":
				targets__[i__] = cvt__4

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

func (q *generatedConversationRequestQueries) FindConversationRequestsByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationRequest, error) {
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

	sqlText__ += "SELECT * FROM conversation_request WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationRequest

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

		var result__ ConversationRequest

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.SerializableValueScanner(&result__.Request)

		cvt__4 := converters.JSONScanner(&result__.Tags)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "conversation_id":
				targets__[i__] = cvt__1

			case "request":
				targets__[i__] = cvt__2

			case "status":
				targets__[i__] = &result__.Status

			case "tags":
				targets__[i__] = cvt__4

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

func (q *generatedConversationRequestQueries) FindRequestsByWindow(ctx context.Context, params *RequestWindowParams) (common.PagedRowSet[RequestWindowRow, int64], error) {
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

	sqlText__ += "WITH page AS ( "
	sqlText__ += "SELECT r.id AS request_id, r.conversation_id, c.mesh_version_id, r.created_at "
	sqlText__ += "FROM conversation_request r "
	sqlText__ += "JOIN conversation c ON c.id = r.conversation_id "
	sqlText__ += "WHERE c.mesh_id = "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", params.MeshID)
	sqlText__ += " "
	sqlText__ += "AND r.created_at >= "
	sqlText__ += vars__.CreatePlaceholder("start_time", params.StartTime)
	sqlText__ += " "
	sqlText__ += "AND r.created_at < "
	sqlText__ += vars__.CreatePlaceholder("end_time", params.EndTime)
	sqlText__ += " "
	if params.HasExcludedTags() {
		sqlText__ += "AND "
		sqlText__ += "NOT COALESCE(partite_json_array_contains(r.tags, "
		sqlText__ += vars__.CreatePlaceholder("excluded_tags", converters.JSONValuer(params.ExcludedTags))
		sqlText__ += " "
		sqlText__ += ") , false) "
	}
	if params.Cursor.IsSet() {
		sqlText__ += "AND "
		sqlText__ += "r.id > "
		sqlText__ += vars__.CreatePlaceholder("cursor", converters.OptionalValuer(params.Cursor, func(src__ int64) driver.Valuer {
			return basicValuer{src: src__}
		}))
		sqlText__ += " "
	}
	sqlText__ += "ORDER BY r.id "
	sqlText__ += "LIMIT ( "
	sqlText__ += vars__.CreatePlaceholder("limit", params.Limit)
	sqlText__ += " "
	sqlText__ += "+ 1) "
	sqlText__ += ") "
	sqlText__ += "SELECT request_id, conversation_id, mesh_version_id, created_at, "
	sqlText__ += "request_id AS __cursor, "
	sqlText__ += "LEAD(request_id) OVER (ORDER BY request_id) IS NULL AS __last "
	sqlText__ += "FROM page ORDER BY request_id LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", params.Limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*common.PagedRow[RequestWindowRow, int64]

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

		var result__ common.PagedRow[RequestWindowRow, int64]

		cvt__3 := converters.EntityIDScanner(&result__.Row.RequestID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.EntityIDScanner(&result__.Row.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "request_id":
				targets__[i__] = cvt__3

			case "conversation_id":
				targets__[i__] = cvt__4

			case "mesh_version_id":
				targets__[i__] = &result__.Row.MeshVersionID

			case "created_at":
				targets__[i__] = &result__.Row.CreatedAt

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

func (q *generatedConversationRequestQueries) GetConversationRequest(ctx context.Context, id ConversationRequestID) (*ConversationRequest, error) {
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

	sqlText__ += "SELECT * FROM conversation_request WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ ConversationRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.SerializableValueScanner(&result__.Request)

	cvt__4 := converters.JSONScanner(&result__.Tags)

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

				case "conversation_id":
					targets__[i__] = cvt__1

				case "request":
					targets__[i__] = cvt__2

				case "status":
					targets__[i__] = &result__.Status

				case "tags":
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

func (q *generatedConversationRequestQueries) SetRequestStatus(ctx context.Context, requestID ConversationRequestID, status ConversationRequestStatus) error {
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

	sqlText__ += "UPDATE conversation_request SET status = "
	sqlText__ += vars__.CreatePlaceholder("status", status)
	sqlText__ += " "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedConversationRequestQueries) findConversationRequestsByIDs(ctx context.Context, conversationID ConversationID, requestIDs modelg.InValues) ([]*ConversationRequest, error) {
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

	sqlText__ += "SELECT * FROM conversation_request WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "AND id IN ( "
	sqlText__ += collectErr__(requestIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") ORDER BY id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationRequest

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

		var result__ ConversationRequest

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.SerializableValueScanner(&result__.Request)

		cvt__4 := converters.JSONScanner(&result__.Tags)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "conversation_id":
				targets__[i__] = cvt__1

			case "request":
				targets__[i__] = cvt__2

			case "status":
				targets__[i__] = &result__.Status

			case "tags":
				targets__[i__] = cvt__4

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

func (q *generatedConversationRequestQueries) findRequestsOfConversationsWithStatus(ctx context.Context, conversationIDs modelg.InValues, status ConversationRequestStatus, forUpdate LockMode) ([]*RequestOfConversation, error) {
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

	sqlText__ += "SELECT id, conversation_id FROM conversation_request "
	sqlText__ += "WHERE conversation_id IN ( "
	sqlText__ += collectErr__(conversationIDs.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += ") AND status = "
	sqlText__ += vars__.CreatePlaceholder("status", status)
	sqlText__ += " "
	sqlText__ += "ORDER BY id "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return forUpdate.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*RequestOfConversation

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

		var result__ RequestOfConversation

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "conversation_id":
				targets__[i__] = cvt__1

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

func (q *generatedConversationRequestQueries) getConversationRequest(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, forUpdate LockMode) (*ConversationRequest, error) {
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

	sqlText__ += "SELECT * FROM conversation_request WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "AND id = "
	sqlText__ += vars__.CreatePlaceholder("request_id", converters.EntityIDValuer(requestID))
	sqlText__ += " "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return forUpdate.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "; "

	var result__ ConversationRequest

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.SerializableValueScanner(&result__.Request)

	cvt__4 := converters.JSONScanner(&result__.Tags)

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

				case "conversation_id":
					targets__[i__] = cvt__1

				case "request":
					targets__[i__] = cvt__2

				case "status":
					targets__[i__] = &result__.Status

				case "tags":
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
