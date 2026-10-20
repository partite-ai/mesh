// Generated source. DO NOT EDIT
package configuration

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/partite-ai/mesh/pkg/datastore/converters"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	"strings"
)

// sometimes required, sometimes not, avoid a compile error
var _ = strings.Contains
var _ = fmt.Errorf
var _ = errors.Join
var _ = sql.Drivers

type AccessPointIssuerQueries struct {
	*generatedAccessPointIssuerQueries
}

func NewAccessPointIssuerQueries(db modelg.DB) AccessPointIssuerQueries {
	return AccessPointIssuerQueries{&generatedAccessPointIssuerQueries{db}}
}

type generatedAccessPointIssuerQueries struct {
	db modelg.DB
}

func (q *generatedAccessPointIssuerQueries) getDb() modelg.DB {
	return q.db
}

var _ accessPointIssuerQueries = (*generatedAccessPointIssuerQueries)(nil)

func (q *generatedAccessPointIssuerQueries) CreateAccessPointIssuer(ctx context.Context, accessPointID AccessPointID, issuer string, audience optional.Optional[string], jwksURL optional.Optional[string], jwks optional.Optional[json.RawMessage]) (*AccessPointIssuer, error) {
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

	sqlText__ += "INSERT INTO access_point_issuer ( "
	sqlText__ += "access_point_id, "
	sqlText__ += "issuer, "
	sqlText__ += "audience, "
	sqlText__ += "jwks_url, "
	sqlText__ += "jwks, "
	sqlText__ += "created_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("access_point_id", converters.EntityIDValuer(accessPointID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("issuer", issuer)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("audience", converters.OptionalValuer(audience, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("jwks_url", converters.OptionalValuer(jwksURL, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("jwks", converters.OptionalValuer(jwks, func(src__ json.RawMessage) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW() "
	sqlText__ += ") RETURNING *; "

	var result__ AccessPointIssuer

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__1 := converters.EntityIDScanner(&result__.AccessPointID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__3 := converters.OptionalScanner(&result__.Audience, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__4 := converters.OptionalScanner(&result__.JwksURL, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__5 := converters.JSONScanner(&result__.JWKS)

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

				case "access_point_id":
					targets__[i__] = cvt__1

				case "issuer":
					targets__[i__] = &result__.Issuer

				case "audience":
					targets__[i__] = cvt__3

				case "jwks_url":
					targets__[i__] = cvt__4

				case "jwks":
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

func (q *generatedAccessPointIssuerQueries) DeleteAccessPointIssuers(ctx context.Context, accessPointID AccessPointID) error {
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

	sqlText__ += "DELETE FROM access_point_issuer WHERE access_point_id = "
	sqlText__ += vars__.CreatePlaceholder("access_point_id", converters.EntityIDValuer(accessPointID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedAccessPointIssuerQueries) FindAccessPointIssuers(ctx context.Context, accessPointID AccessPointID) ([]*AccessPointIssuer, error) {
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

	sqlText__ += "SELECT * FROM access_point_issuer WHERE access_point_id = "
	sqlText__ += vars__.CreatePlaceholder("access_point_id", converters.EntityIDValuer(accessPointID))
	sqlText__ += " "
	sqlText__ += "ORDER BY id ASC; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*AccessPointIssuer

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

		var result__ AccessPointIssuer

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.AccessPointID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__3 := converters.OptionalScanner(&result__.Audience, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__4 := converters.OptionalScanner(&result__.JwksURL, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__5 := converters.JSONScanner(&result__.JWKS)

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "access_point_id":
				targets__[i__] = cvt__1

			case "issuer":
				targets__[i__] = &result__.Issuer

			case "audience":
				targets__[i__] = cvt__3

			case "jwks_url":
				targets__[i__] = cvt__4

			case "jwks":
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
