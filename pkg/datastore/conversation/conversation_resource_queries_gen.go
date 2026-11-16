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

type ConversationResourceQueries struct {
	*generatedConversationResourceQueries
}

func NewConversationResourceQueries(db modelg.DB) ConversationResourceQueries {
	return ConversationResourceQueries{&generatedConversationResourceQueries{db}}
}

type generatedConversationResourceQueries struct {
	db modelg.DB
}

func (q *generatedConversationResourceQueries) getDb() modelg.DB {
	return q.db
}

var _ conversationResourceQueries = (*generatedConversationResourceQueries)(nil)

func (q *generatedConversationResourceQueries) CreateConversationResource(ctx context.Context, params *ConversationResourceCreateParams) (*ConversationResource, error) {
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
	sqlText__ += "conversation_resource( "
	sqlText__ += "conversation_id, "
	sqlText__ += "handle, "
	sqlText__ += "kind, "
	sqlText__ += "source, "
	sqlText__ += "uri, "
	sqlText__ += "name, "
	sqlText__ += "description, "
	sqlText__ += "mime_type, "
	sqlText__ += "meta, "
	sqlText__ += "asset_id, "
	sqlText__ += "size, "
	sqlText__ += "last_modified, "
	sqlText__ += "user_only, "
	sqlText__ += "read_of_handle, "
	sqlText__ += "read_offset, "
	sqlText__ += "read_limit, "
	sqlText__ += "created_at "
	sqlText__ += ") "
	sqlText__ += "VALUES "
	sqlText__ += "( "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(params.ConversationID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("handle", params.Handle)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("kind", params.Kind)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("source", params.Source)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("uri", params.URI)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("description", params.Description)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("mime_type", params.MimeType)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("meta", converters.SerializableValueValuer(params.Meta))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("asset_id", converters.OptionalValuer(params.AssetID, func(src__ AssetID) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("size", converters.OptionalValuer(params.Size, func(src__ int64) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("last_modified", converters.OptionalValuer(params.LastModified, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("user_only", params.UserOnly)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("read_of_handle", converters.OptionalValuer(params.ReadOfHandle, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("read_offset", converters.OptionalValuer(params.ReadOffset, func(src__ int) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("read_limit", converters.OptionalValuer(params.ReadLimit, func(src__ int) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") "
	sqlText__ += "ON CONFLICT(conversation_id, source, uri) WHERE kind = 'link' DO UPDATE SET "
	sqlText__ += "conversation_id = conversation_resource.conversation_id "
	sqlText__ += "RETURNING *; "

	var result__ ConversationResource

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

	cvt__9 := converters.SerializableValueScanner(&result__.Meta)

	cvt__10 := converters.OptionalScanner(&result__.AssetID, func(dst__ *AssetID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__11 := converters.OptionalScanner(&result__.Size, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__12 := converters.OptionalScanner(&result__.LastModified, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__14 := converters.OptionalScanner(&result__.ReadOfHandle, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__15 := converters.OptionalScanner(&result__.ReadOffset, func(dst__ *int) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__16 := converters.OptionalScanner(&result__.ReadLimit, func(dst__ *int) sql.Scanner {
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

				case "conversation_id":
					targets__[i__] = cvt__1

				case "handle":
					targets__[i__] = &result__.Handle

				case "kind":
					targets__[i__] = &result__.Kind

				case "source":
					targets__[i__] = &result__.Source

				case "uri":
					targets__[i__] = &result__.URI

				case "name":
					targets__[i__] = &result__.Name

				case "description":
					targets__[i__] = &result__.Description

				case "mime_type":
					targets__[i__] = &result__.MimeType

				case "meta":
					targets__[i__] = cvt__9

				case "asset_id":
					targets__[i__] = cvt__10

				case "size":
					targets__[i__] = cvt__11

				case "last_modified":
					targets__[i__] = cvt__12

				case "user_only":
					targets__[i__] = &result__.UserOnly

				case "read_of_handle":
					targets__[i__] = cvt__14

				case "read_offset":
					targets__[i__] = cvt__15

				case "read_limit":
					targets__[i__] = cvt__16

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

func (q *generatedConversationResourceQueries) FindConversationLinkBySourceAndURI(ctx context.Context, conversationID ConversationID, source string, uri string) ([]*ConversationResource, error) {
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
	sqlText__ += "FROM conversation_resource "
	sqlText__ += "WHERE "
	sqlText__ += "conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "AND kind = 'link' "
	sqlText__ += "AND source = "
	sqlText__ += vars__.CreatePlaceholder("source", source)
	sqlText__ += " "
	sqlText__ += "AND uri = "
	sqlText__ += vars__.CreatePlaceholder("uri", uri)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationResource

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

		var result__ ConversationResource

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.SerializableValueScanner(&result__.Meta)

		cvt__10 := converters.OptionalScanner(&result__.AssetID, func(dst__ *AssetID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__11 := converters.OptionalScanner(&result__.Size, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.OptionalScanner(&result__.LastModified, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__14 := converters.OptionalScanner(&result__.ReadOfHandle, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__15 := converters.OptionalScanner(&result__.ReadOffset, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__16 := converters.OptionalScanner(&result__.ReadLimit, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "conversation_id":
				targets__[i__] = cvt__1

			case "handle":
				targets__[i__] = &result__.Handle

			case "kind":
				targets__[i__] = &result__.Kind

			case "source":
				targets__[i__] = &result__.Source

			case "uri":
				targets__[i__] = &result__.URI

			case "name":
				targets__[i__] = &result__.Name

			case "description":
				targets__[i__] = &result__.Description

			case "mime_type":
				targets__[i__] = &result__.MimeType

			case "meta":
				targets__[i__] = cvt__9

			case "asset_id":
				targets__[i__] = cvt__10

			case "size":
				targets__[i__] = cvt__11

			case "last_modified":
				targets__[i__] = cvt__12

			case "user_only":
				targets__[i__] = &result__.UserOnly

			case "read_of_handle":
				targets__[i__] = cvt__14

			case "read_offset":
				targets__[i__] = cvt__15

			case "read_limit":
				targets__[i__] = cvt__16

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

func (q *generatedConversationResourceQueries) FindConversationResourceArgumentMediaTypes(ctx context.Context, conversationID ConversationID) ([]string, error) {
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

	sqlText__ += "SELECT DISTINCT mime_type FROM conversation_resource "
	sqlText__ += "WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "AND kind IN ( 'embedded' , 'link' ) AND NOT user_only; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []string

	rowItr__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	var targets__ []any
	for row__, err__ := range rowItr__ {
		if err__ != nil {
			return nil, err__
		}

		var result__ string

		targets__ = []any{

			&result__,
		}

		if err := row__.Scan(targets__...); err != nil {
			return nil, err
		}

		allRows__ = append(allRows__, result__)

	}

	return allRows__, nil

}

func (q *generatedConversationResourceQueries) FindConversationResourcesByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationResource, error) {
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
	sqlText__ += "FROM conversation_resource "
	sqlText__ += "WHERE "
	sqlText__ += "conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationResource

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

		var result__ ConversationResource

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__9 := converters.SerializableValueScanner(&result__.Meta)

		cvt__10 := converters.OptionalScanner(&result__.AssetID, func(dst__ *AssetID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__11 := converters.OptionalScanner(&result__.Size, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__12 := converters.OptionalScanner(&result__.LastModified, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__14 := converters.OptionalScanner(&result__.ReadOfHandle, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__15 := converters.OptionalScanner(&result__.ReadOffset, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__16 := converters.OptionalScanner(&result__.ReadLimit, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "conversation_id":
				targets__[i__] = cvt__1

			case "handle":
				targets__[i__] = &result__.Handle

			case "kind":
				targets__[i__] = &result__.Kind

			case "source":
				targets__[i__] = &result__.Source

			case "uri":
				targets__[i__] = &result__.URI

			case "name":
				targets__[i__] = &result__.Name

			case "description":
				targets__[i__] = &result__.Description

			case "mime_type":
				targets__[i__] = &result__.MimeType

			case "meta":
				targets__[i__] = cvt__9

			case "asset_id":
				targets__[i__] = cvt__10

			case "size":
				targets__[i__] = cvt__11

			case "last_modified":
				targets__[i__] = cvt__12

			case "user_only":
				targets__[i__] = &result__.UserOnly

			case "read_of_handle":
				targets__[i__] = cvt__14

			case "read_offset":
				targets__[i__] = cvt__15

			case "read_limit":
				targets__[i__] = cvt__16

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

func (q *generatedConversationResourceQueries) FindConversationResourcesWithAssets(ctx context.Context, conversationID ConversationID, handles modelg.InValues) ([]*ConversationResourceWithAsset, error) {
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
	sqlText__ += "conversation_resource.*, "
	sqlText__ += "conversation_asset.expose_to_model AS asset_expose_to_model, "
	sqlText__ += "conversation_blob.size AS asset_size, "
	sqlText__ += "conversation_asset.filename AS asset_filename, "
	sqlText__ += "conversation_asset.content_type AS asset_content_type, "
	sqlText__ += "conversation_asset.blob_id AS asset_blob_id "
	sqlText__ += "FROM conversation_resource "
	sqlText__ += "LEFT JOIN conversation_asset ON conversation_asset.id = conversation_resource.asset_id "
	sqlText__ += "LEFT JOIN conversation_blob ON conversation_blob.id = conversation_asset.blob_id "
	sqlText__ += "WHERE conversation_resource.conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	if handles.HasValues() {
		sqlText__ += "AND conversation_resource.handle IN ( "
		sqlText__ += collectErr__(handles.SQLText(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
		sqlText__ += ") "
	}
	sqlText__ += "ORDER BY conversation_resource.id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ConversationResourceWithAsset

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

		var result__ ConversationResourceWithAsset

		cvt__6 := converters.EntityIDScanner(&result__.Resource.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.EntityIDScanner(&result__.Resource.ConversationID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__15 := converters.SerializableValueScanner(&result__.Resource.Meta)

		cvt__16 := converters.OptionalScanner(&result__.Resource.AssetID, func(dst__ *AssetID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__17 := converters.OptionalScanner(&result__.Resource.Size, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__18 := converters.OptionalScanner(&result__.Resource.LastModified, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__20 := converters.OptionalScanner(&result__.Resource.ReadOfHandle, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__21 := converters.OptionalScanner(&result__.Resource.ReadOffset, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__22 := converters.OptionalScanner(&result__.Resource.ReadLimit, func(dst__ *int) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.OptionalScanner(&result__.AssetExposeToModel, func(dst__ *bool) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__2 := converters.OptionalScanner(&result__.AssetSize, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.OptionalScanner(&result__.AssetFilename, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.OptionalScanner(&result__.AssetContentType, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.OptionalScanner(&result__.AssetBlobID, func(dst__ *BlobID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__6

			case "conversation_id":
				targets__[i__] = cvt__7

			case "handle":
				targets__[i__] = &result__.Resource.Handle

			case "kind":
				targets__[i__] = &result__.Resource.Kind

			case "source":
				targets__[i__] = &result__.Resource.Source

			case "uri":
				targets__[i__] = &result__.Resource.URI

			case "name":
				targets__[i__] = &result__.Resource.Name

			case "description":
				targets__[i__] = &result__.Resource.Description

			case "mime_type":
				targets__[i__] = &result__.Resource.MimeType

			case "meta":
				targets__[i__] = cvt__15

			case "asset_id":
				targets__[i__] = cvt__16

			case "size":
				targets__[i__] = cvt__17

			case "last_modified":
				targets__[i__] = cvt__18

			case "user_only":
				targets__[i__] = &result__.Resource.UserOnly

			case "read_of_handle":
				targets__[i__] = cvt__20

			case "read_offset":
				targets__[i__] = cvt__21

			case "read_limit":
				targets__[i__] = cvt__22

			case "created_at":
				targets__[i__] = &result__.Resource.CreatedAt

			case "resource":
				targets__[i__] = &result__.Resource

			case "asset_expose_to_model":
				targets__[i__] = cvt__1

			case "asset_size":
				targets__[i__] = cvt__2

			case "asset_filename":
				targets__[i__] = cvt__3

			case "asset_content_type":
				targets__[i__] = cvt__4

			case "asset_blob_id":
				targets__[i__] = cvt__5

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

func (q *generatedConversationResourceQueries) HasConversationResources(ctx context.Context, conversationID ConversationID) (bool, error) {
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

	sqlText__ += "SELECT EXISTS (SELECT 1 FROM conversation_resource WHERE conversation_id = "
	sqlText__ += vars__.CreatePlaceholder("conversation_id", converters.EntityIDValuer(conversationID))
	sqlText__ += " "
	sqlText__ += ") ; "

	var result__ bool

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
