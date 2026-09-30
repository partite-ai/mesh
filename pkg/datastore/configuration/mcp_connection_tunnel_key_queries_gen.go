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
	"github.com/partite-ai/optional"
	"strings"
	"time"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type McpConnectionTunnelKeyQueries struct {
	*generatedMcpConnectionTunnelKeyQueries
}

func NewMcpConnectionTunnelKeyQueries(db modelg.DB) McpConnectionTunnelKeyQueries {
	return McpConnectionTunnelKeyQueries{&generatedMcpConnectionTunnelKeyQueries{db}}
}

type generatedMcpConnectionTunnelKeyQueries struct {
	db modelg.DB
}

func (q *generatedMcpConnectionTunnelKeyQueries) getDb() modelg.DB {
	return q.db
}

var _ mcpConnectionTunnelKeyQueries = (*generatedMcpConnectionTunnelKeyQueries)(nil)

func (q *generatedMcpConnectionTunnelKeyQueries) AttachMcpConnectionTunnelKey(ctx context.Context, id McpConnectionTunnelKeyID, subscriptionID McpConnectionSubscriptionID) (McpConnectionTunnelKeyID, error) {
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

	sqlText__ += "UPDATE mcp_connection_tunnel_key "
	sqlText__ += "SET subscription_id = "
	sqlText__ += vars__.CreatePlaceholder("subscription_id", converters.EntityIDValuer(subscriptionID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "AND subscription_id IS NULL "
	sqlText__ += "RETURNING mcp_connection_tunnel_key.id; "

	var result__ McpConnectionTunnelKeyID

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

func (q *generatedMcpConnectionTunnelKeyQueries) CreateMcpConnectionTunnelKey(ctx context.Context, subscriptionID optional.Optional[McpConnectionSubscriptionID], label string, kid string, secretHash []byte, expiresAt optional.Optional[time.Time]) (*McpConnectionTunnelKey, error) {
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

	sqlText__ += "INSERT INTO mcp_connection_tunnel_key ( "
	sqlText__ += "subscription_id, "
	sqlText__ += "label, "
	sqlText__ += "kid, "
	sqlText__ += "secret_hash, "
	sqlText__ += "expires_at, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("subscription_id", converters.OptionalValuer(subscriptionID, func(src__ McpConnectionSubscriptionID) driver.Valuer {
		return converters.EntityIDValuer(src__)
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("label", label)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("kid", kid)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("secret_hash", secretHash)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("expires_at", converters.OptionalValuer(expiresAt, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ McpConnectionTunnelKey

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.OptionalScanner(&result__.SubscriptionID, func(dst__ *McpConnectionSubscriptionID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__5 := converters.OptionalScanner(&result__.ExpiresAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.RevokedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.LastUsedAt, func(dst__ *time.Time) sql.Scanner {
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

				case "subscription_id":
					targets__[i__] = cvt__1

				case "label":
					targets__[i__] = &result__.Label

				case "kid":
					targets__[i__] = &result__.Kid

				case "secret_hash":
					targets__[i__] = &result__.SecretHash

				case "expires_at":
					targets__[i__] = cvt__5

				case "revoked_at":
					targets__[i__] = cvt__6

				case "last_used_at":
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

func (q *generatedMcpConnectionTunnelKeyQueries) DeleteUnattachedMcpConnectionTunnelKeys(ctx context.Context, createdBefore time.Time) error {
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

	sqlText__ += "DELETE FROM mcp_connection_tunnel_key "
	sqlText__ += "WHERE subscription_id IS NULL "
	sqlText__ += "AND created_at < "
	sqlText__ += vars__.CreatePlaceholder("created_before", createdBefore)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpConnectionTunnelKeyQueries) FindMcpConnectionTunnelKeys(ctx context.Context, subscriptionID McpConnectionSubscriptionID) ([]*McpConnectionTunnelKey, error) {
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
	sqlText__ += "FROM mcp_connection_tunnel_key "
	sqlText__ += "WHERE subscription_id = "
	sqlText__ += vars__.CreatePlaceholder("subscription_id", converters.EntityIDValuer(subscriptionID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*McpConnectionTunnelKey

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

		var result__ McpConnectionTunnelKey

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.OptionalScanner(&result__.SubscriptionID, func(dst__ *McpConnectionSubscriptionID) sql.Scanner {
			return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
				return basicScanner{dest: dst__}
			})
		})

		cvt__5 := converters.OptionalScanner(&result__.ExpiresAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.RevokedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.OptionalScanner(&result__.LastUsedAt, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "subscription_id":
				targets__[i__] = cvt__1

			case "label":
				targets__[i__] = &result__.Label

			case "kid":
				targets__[i__] = &result__.Kid

			case "secret_hash":
				targets__[i__] = &result__.SecretHash

			case "expires_at":
				targets__[i__] = cvt__5

			case "revoked_at":
				targets__[i__] = cvt__6

			case "last_used_at":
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

func (q *generatedMcpConnectionTunnelKeyQueries) GetMcpConnectionTunnelKey(ctx context.Context, id McpConnectionTunnelKeyID) (*McpConnectionTunnelKey, error) {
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
	sqlText__ += "FROM mcp_connection_tunnel_key "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	var result__ McpConnectionTunnelKey

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.OptionalScanner(&result__.SubscriptionID, func(dst__ *McpConnectionSubscriptionID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__5 := converters.OptionalScanner(&result__.ExpiresAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.RevokedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.LastUsedAt, func(dst__ *time.Time) sql.Scanner {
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

				case "subscription_id":
					targets__[i__] = cvt__1

				case "label":
					targets__[i__] = &result__.Label

				case "kid":
					targets__[i__] = &result__.Kid

				case "secret_hash":
					targets__[i__] = &result__.SecretHash

				case "expires_at":
					targets__[i__] = cvt__5

				case "revoked_at":
					targets__[i__] = cvt__6

				case "last_used_at":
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

func (q *generatedMcpConnectionTunnelKeyQueries) GetMcpConnectionTunnelKeyByKid(ctx context.Context, kid string) (*McpConnectionTunnelKeyResolution, error) {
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
	sqlText__ += "mcp_connection_tunnel_key.id AS id, "
	sqlText__ += "mcp_connection_subscription.connection_id AS connection_id, "
	sqlText__ += "mcp_connection_tunnel_key.subscription_id AS subscription_id, "
	sqlText__ += "mcp_connection_tunnel_key.label AS label, "
	sqlText__ += "mcp_connection_tunnel_key.secret_hash AS secret_hash, "
	sqlText__ += "mcp_connection_tunnel_key.expires_at AS expires_at, "
	sqlText__ += "mcp_connection_tunnel_key.revoked_at AS revoked_at "
	sqlText__ += "FROM mcp_connection_tunnel_key "
	sqlText__ += "INNER JOIN mcp_connection_subscription "
	sqlText__ += "ON mcp_connection_subscription.id = mcp_connection_tunnel_key.subscription_id "
	sqlText__ += "WHERE mcp_connection_tunnel_key.kid = "
	sqlText__ += vars__.CreatePlaceholder("kid", kid)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ McpConnectionTunnelKeyResolution

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.ConnectionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__2 := converters.EntityIDScanner(&result__.SubscriptionID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.OptionalScanner(&result__.ExpiresAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.RevokedAt, func(dst__ *time.Time) sql.Scanner {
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

				case "connection_id":
					targets__[i__] = cvt__1

				case "subscription_id":
					targets__[i__] = cvt__2

				case "label":
					targets__[i__] = &result__.Label

				case "secret_hash":
					targets__[i__] = &result__.SecretHash

				case "expires_at":
					targets__[i__] = cvt__5

				case "revoked_at":
					targets__[i__] = cvt__6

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

func (q *generatedMcpConnectionTunnelKeyQueries) LocateMcpConnectionTunnelKey(ctx context.Context, kid string) (*McpConnectionTunnelKey, error) {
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
	sqlText__ += "FROM mcp_connection_tunnel_key "
	sqlText__ += "WHERE kid = "
	sqlText__ += vars__.CreatePlaceholder("kid", kid)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ McpConnectionTunnelKey

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.OptionalScanner(&result__.SubscriptionID, func(dst__ *McpConnectionSubscriptionID) sql.Scanner {
		return converters.EntityIDScanner(dst__, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})
	})

	cvt__5 := converters.OptionalScanner(&result__.ExpiresAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.RevokedAt, func(dst__ *time.Time) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.LastUsedAt, func(dst__ *time.Time) sql.Scanner {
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

				case "subscription_id":
					targets__[i__] = cvt__1

				case "label":
					targets__[i__] = &result__.Label

				case "kid":
					targets__[i__] = &result__.Kid

				case "secret_hash":
					targets__[i__] = &result__.SecretHash

				case "expires_at":
					targets__[i__] = cvt__5

				case "revoked_at":
					targets__[i__] = cvt__6

				case "last_used_at":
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

func (q *generatedMcpConnectionTunnelKeyQueries) RevokeMcpConnectionTunnelKey(ctx context.Context, id McpConnectionTunnelKeyID, revokedAt time.Time) error {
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

	sqlText__ += "UPDATE mcp_connection_tunnel_key "
	sqlText__ += "SET revoked_at = "
	sqlText__ += vars__.CreatePlaceholder("revoked_at", revokedAt)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "AND revoked_at IS NULL; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedMcpConnectionTunnelKeyQueries) TouchMcpConnectionTunnelKey(ctx context.Context, id McpConnectionTunnelKeyID, lastUsedAt time.Time) error {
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

	sqlText__ += "UPDATE mcp_connection_tunnel_key "
	sqlText__ += "SET last_used_at = "
	sqlText__ += vars__.CreatePlaceholder("last_used_at", lastUsedAt)
	sqlText__ += " "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(id))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
