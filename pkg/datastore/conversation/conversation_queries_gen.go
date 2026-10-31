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

type ConversationQueries struct {
	*generatedConversationQueries
}

func NewConversationQueries(db modelg.DB) ConversationQueries {
	return ConversationQueries{&generatedConversationQueries{db}}
}

type generatedConversationQueries struct {
	db modelg.DB
}

func (q *generatedConversationQueries) getDb() modelg.DB {
	return q.db
}

var _ conversationQueries = (*generatedConversationQueries)(nil)

func (q *generatedConversationQueries) CreateConversation(ctx context.Context, params *ConversationCreateParams) (*Conversation, error) {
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
	sqlText__ += "conversation(mesh_id, mesh_version_id, external_id, tags, notification_channel_id, tracing_enabled, owner_access_point_id, owner_issuer, owner_subject, route_id, created_at, updated_at) "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("mesh_id", params.MeshID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("mesh_version_id", params.MeshVersionID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("external_id", converters.OptionalValuer(params.ExternalID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tags", converters.JSONValuer(params.Tags))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("notification_channel_id", converters.OptionalValuer(params.NotificationChannelID, func(src__ NotificationChannelID) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("tracing_enabled", params.TracingEnabled)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("owner_access_point_id", converters.OptionalValuer(params.OwnerAccessPointID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("owner_issuer", converters.OptionalValuer(params.OwnerIssuer, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("owner_subject", converters.OptionalValuer(params.OwnerSubject, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("route_id", converters.OptionalValuer(params.RouteID, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", NOW(), NOW()) RETURNING *; "

	var result__ Conversation

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.OptionalScanner(&result__.ExternalID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.Tags)

	cvt__5 := converters.OptionalScanner(&result__.NotificationChannelID, func(dst__ *NotificationChannelID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__7 := converters.OptionalScanner(&result__.OwnerAccessPointID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.OwnerIssuer, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.OptionalScanner(&result__.OwnerSubject, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.OptionalScanner(&result__.RouteID, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = &result__.MeshID

				case "mesh_version_id":
					targets__[i__] = &result__.MeshVersionID

				case "external_id":
					targets__[i__] = cvt__3

				case "tags":
					targets__[i__] = cvt__4

				case "notification_channel_id":
					targets__[i__] = cvt__5

				case "tracing_enabled":
					targets__[i__] = &result__.TracingEnabled

				case "owner_access_point_id":
					targets__[i__] = cvt__7

				case "owner_issuer":
					targets__[i__] = cvt__8

				case "owner_subject":
					targets__[i__] = cvt__9

				case "route_id":
					targets__[i__] = cvt__10

				case "last_turn_sequence":
					targets__[i__] = &result__.LastTurnSequence

				case "last_resource_number":
					targets__[i__] = &result__.LastResourceNumber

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

func (q *generatedConversationQueries) DeleteConversation(ctx context.Context, id ConversationID) error {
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

	sqlText__ += "DELETE FROM conversation WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedConversationQueries) FindIdleConversations(ctx context.Context, idleSince time.Time, limit int) ([]*Conversation, error) {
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

	sqlText__ += "SELECT * FROM conversation "
	sqlText__ += "WHERE created_at < "
	sqlText__ += vars__.CreatePlaceholder("idle_since", idleSince)
	sqlText__ += " "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM conversation_request "
	sqlText__ += "WHERE conversation_request.conversation_id = conversation.id "
	sqlText__ += "AND conversation_request.created_at >= "
	sqlText__ += vars__.CreatePlaceholder("idle_since", idleSince)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "AND NOT EXISTS ( "
	sqlText__ += "SELECT 1 FROM conversation_request "
	sqlText__ += "JOIN conversation_request_output ON conversation_request_output.request_id = conversation_request.id "
	sqlText__ += "WHERE conversation_request.conversation_id = conversation.id "
	sqlText__ += "AND conversation_request_output.created_at >= "
	sqlText__ += vars__.CreatePlaceholder("idle_since", idleSince)
	sqlText__ += " "
	sqlText__ += ") "
	sqlText__ += "ORDER BY id "
	sqlText__ += "LIMIT "
	sqlText__ += vars__.CreatePlaceholder("limit", limit)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Conversation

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

		var result__ Conversation

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.OptionalScanner(&result__.ExternalID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.JSONScanner(&result__.Tags)

		cvt__5 := converters.OptionalScanner(&result__.NotificationChannelID, func(dst__ *NotificationChannelID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__7 := converters.OptionalScanner(&result__.OwnerAccessPointID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.OptionalScanner(&result__.OwnerIssuer, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.OptionalScanner(&result__.OwnerSubject, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__10 := converters.OptionalScanner(&result__.RouteID, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "mesh_id":
				targets__[i__] = &result__.MeshID

			case "mesh_version_id":
				targets__[i__] = &result__.MeshVersionID

			case "external_id":
				targets__[i__] = cvt__3

			case "tags":
				targets__[i__] = cvt__4

			case "notification_channel_id":
				targets__[i__] = cvt__5

			case "tracing_enabled":
				targets__[i__] = &result__.TracingEnabled

			case "owner_access_point_id":
				targets__[i__] = cvt__7

			case "owner_issuer":
				targets__[i__] = cvt__8

			case "owner_subject":
				targets__[i__] = cvt__9

			case "route_id":
				targets__[i__] = cvt__10

			case "last_turn_sequence":
				targets__[i__] = &result__.LastTurnSequence

			case "last_resource_number":
				targets__[i__] = &result__.LastResourceNumber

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

func (q *generatedConversationQueries) GetConversation(ctx context.Context, id ConversationID) (*Conversation, error) {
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

	sqlText__ += "SELECT * FROM conversation WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ Conversation

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.OptionalScanner(&result__.ExternalID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.Tags)

	cvt__5 := converters.OptionalScanner(&result__.NotificationChannelID, func(dst__ *NotificationChannelID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__7 := converters.OptionalScanner(&result__.OwnerAccessPointID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.OwnerIssuer, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.OptionalScanner(&result__.OwnerSubject, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.OptionalScanner(&result__.RouteID, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = &result__.MeshID

				case "mesh_version_id":
					targets__[i__] = &result__.MeshVersionID

				case "external_id":
					targets__[i__] = cvt__3

				case "tags":
					targets__[i__] = cvt__4

				case "notification_channel_id":
					targets__[i__] = cvt__5

				case "tracing_enabled":
					targets__[i__] = &result__.TracingEnabled

				case "owner_access_point_id":
					targets__[i__] = cvt__7

				case "owner_issuer":
					targets__[i__] = cvt__8

				case "owner_subject":
					targets__[i__] = cvt__9

				case "route_id":
					targets__[i__] = cvt__10

				case "last_turn_sequence":
					targets__[i__] = &result__.LastTurnSequence

				case "last_resource_number":
					targets__[i__] = &result__.LastResourceNumber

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

func (q *generatedConversationQueries) GetConversationByExternalID(ctx context.Context, externalID string) (*Conversation, error) {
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

	sqlText__ += "SELECT * FROM conversation WHERE external_id = "
	sqlText__ += vars__.CreatePlaceholder("external_id", externalID)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ Conversation

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.OptionalScanner(&result__.ExternalID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.JSONScanner(&result__.Tags)

	cvt__5 := converters.OptionalScanner(&result__.NotificationChannelID, func(dst__ *NotificationChannelID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__7 := converters.OptionalScanner(&result__.OwnerAccessPointID, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.OwnerIssuer, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__9 := converters.OptionalScanner(&result__.OwnerSubject, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__10 := converters.OptionalScanner(&result__.RouteID, func(dst__ *string) sql.Scanner {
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

				case "mesh_id":
					targets__[i__] = &result__.MeshID

				case "mesh_version_id":
					targets__[i__] = &result__.MeshVersionID

				case "external_id":
					targets__[i__] = cvt__3

				case "tags":
					targets__[i__] = cvt__4

				case "notification_channel_id":
					targets__[i__] = cvt__5

				case "tracing_enabled":
					targets__[i__] = &result__.TracingEnabled

				case "owner_access_point_id":
					targets__[i__] = cvt__7

				case "owner_issuer":
					targets__[i__] = cvt__8

				case "owner_subject":
					targets__[i__] = cvt__9

				case "route_id":
					targets__[i__] = cvt__10

				case "last_turn_sequence":
					targets__[i__] = &result__.LastTurnSequence

				case "last_resource_number":
					targets__[i__] = &result__.LastResourceNumber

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

func (q *generatedConversationQueries) IncrementConversationLastResourceNumber(ctx context.Context, id ConversationID) (int64, error) {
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

	sqlText__ += "UPDATE conversation "
	sqlText__ += "SET last_resource_number = last_resource_number + 1 "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING last_resource_number; "

	var result__ int64

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return result__, err__
		}

		if targets__ == nil {

			targets__ = []any{

				&result__,
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return result__, err
		}
		return result__, nil
	}

	return result__, sql.ErrNoRows

}

func (q *generatedConversationQueries) IncrementConversationLastTurnSequence(ctx context.Context, id ConversationID) (int64, error) {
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

	sqlText__ += "UPDATE conversation "
	sqlText__ += "SET last_turn_sequence = last_turn_sequence + 1 "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "RETURNING last_turn_sequence; "

	var result__ int64

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any

	for row__, err__ := range rowIter__ {
		if err__ != nil {
			return result__, err__
		}

		if targets__ == nil {

			targets__ = []any{

				&result__,
			}

		}

		if err := row__.Scan(targets__...); err != nil {
			return result__, err
		}
		return result__, nil
	}

	return result__, sql.ErrNoRows

}
