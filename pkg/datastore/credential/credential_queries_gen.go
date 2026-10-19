// Generated source. DO NOT EDIT
package credential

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

type CredentialQueries struct {
	*generatedCredentialQueries
}

func NewCredentialQueries(db modelg.DB) CredentialQueries {
	return CredentialQueries{&generatedCredentialQueries{db}}
}

type generatedCredentialQueries struct {
	db modelg.DB
}

func (q *generatedCredentialQueries) getDb() modelg.DB {
	return q.db
}

var _ credentialQueries = (*generatedCredentialQueries)(nil)

func (q *generatedCredentialQueries) DeleteCredential(ctx context.Context, ownerKind string, ownerID string, name string) error {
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

	sqlText__ += "DELETE FROM credential "
	sqlText__ += "WHERE owner_kind = "
	sqlText__ += vars__.CreatePlaceholder("owner_kind", ownerKind)
	sqlText__ += " "
	sqlText__ += "AND owner_id = "
	sqlText__ += vars__.CreatePlaceholder("owner_id", ownerID)
	sqlText__ += " "
	sqlText__ += "AND name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedCredentialQueries) DeleteOwnerCredentials(ctx context.Context, ownerKind string, ownerID string) error {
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

	sqlText__ += "DELETE FROM credential "
	sqlText__ += "WHERE owner_kind = "
	sqlText__ += vars__.CreatePlaceholder("owner_kind", ownerKind)
	sqlText__ += " "
	sqlText__ += "AND owner_id = "
	sqlText__ += vars__.CreatePlaceholder("owner_id", ownerID)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedCredentialQueries) FindCredentials(ctx context.Context, ownerKind string, ownerID string) ([]*Credential, error) {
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
	sqlText__ += "FROM credential "
	sqlText__ += "WHERE owner_kind = "
	sqlText__ += vars__.CreatePlaceholder("owner_kind", ownerKind)
	sqlText__ += " "
	sqlText__ += "AND owner_id = "
	sqlText__ += vars__.CreatePlaceholder("owner_id", ownerID)
	sqlText__ += " "
	sqlText__ += "ORDER BY name; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Credential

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

		var result__ Credential

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.TokenGrant, func(dst__ *[]byte) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.OptionalScanner(&result__.AccessTokenType, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.OptionalScanner(&result__.AccessTokenExpiry, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "owner_kind":
				targets__[i__] = &result__.OwnerKind

			case "owner_id":
				targets__[i__] = &result__.OwnerID

			case "name":
				targets__[i__] = &result__.Name

			case "method":
				targets__[i__] = &result__.Method

			case "metadata":
				targets__[i__] = &result__.Metadata

			case "token_grant":
				targets__[i__] = cvt__6

			case "access_token_type":
				targets__[i__] = cvt__7

			case "access_token_expiry":
				targets__[i__] = cvt__8

			case "version":
				targets__[i__] = &result__.Version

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

func (q *generatedCredentialQueries) FindCredentialsByMethod(ctx context.Context, method string) ([]*Credential, error) {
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
	sqlText__ += "FROM credential "
	sqlText__ += "WHERE method = "
	sqlText__ += vars__.CreatePlaceholder("method", method)
	sqlText__ += " "
	sqlText__ += "ORDER BY id; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*Credential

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

		var result__ Credential

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__6 := converters.OptionalScanner(&result__.TokenGrant, func(dst__ *[]byte) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__7 := converters.OptionalScanner(&result__.AccessTokenType, func(dst__ *string) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__8 := converters.OptionalScanner(&result__.AccessTokenExpiry, func(dst__ *time.Time) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "owner_kind":
				targets__[i__] = &result__.OwnerKind

			case "owner_id":
				targets__[i__] = &result__.OwnerID

			case "name":
				targets__[i__] = &result__.Name

			case "method":
				targets__[i__] = &result__.Method

			case "metadata":
				targets__[i__] = &result__.Metadata

			case "token_grant":
				targets__[i__] = cvt__6

			case "access_token_type":
				targets__[i__] = cvt__7

			case "access_token_expiry":
				targets__[i__] = cvt__8

			case "version":
				targets__[i__] = &result__.Version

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

func (q *generatedCredentialQueries) GetCredential(ctx context.Context, ownerKind string, ownerID string, name string, lockMode LockMode) (*Credential, error) {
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
	sqlText__ += "FROM credential "
	sqlText__ += "WHERE owner_kind = "
	sqlText__ += vars__.CreatePlaceholder("owner_kind", ownerKind)
	sqlText__ += " "
	sqlText__ += "AND owner_id = "
	sqlText__ += vars__.CreatePlaceholder("owner_id", ownerID)
	sqlText__ += " "
	sqlText__ += "AND name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += collectErr__(func(tctx *modelg.SQLTexterContext) (string, error) { return lockMode.SQLText(tctx.Mode), nil }(&modelg.SQLTexterContext{Context: ctx, Vars: vars__, Mode: ""})) + " "
	sqlText__ += "; "

	var result__ Credential

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.TokenGrant, func(dst__ *[]byte) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.AccessTokenType, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.AccessTokenExpiry, func(dst__ *time.Time) sql.Scanner {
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

				case "owner_kind":
					targets__[i__] = &result__.OwnerKind

				case "owner_id":
					targets__[i__] = &result__.OwnerID

				case "name":
					targets__[i__] = &result__.Name

				case "method":
					targets__[i__] = &result__.Method

				case "metadata":
					targets__[i__] = &result__.Metadata

				case "token_grant":
					targets__[i__] = cvt__6

				case "access_token_type":
					targets__[i__] = cvt__7

				case "access_token_expiry":
					targets__[i__] = cvt__8

				case "version":
					targets__[i__] = &result__.Version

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

func (q *generatedCredentialQueries) SetCredentialAccessToken(ctx context.Context, params *SetCredentialAccessTokenParams) (*Credential, error) {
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

	sqlText__ += "UPDATE credential "
	sqlText__ += "SET access_token_type = "
	sqlText__ += vars__.CreatePlaceholder("access_token_type", converters.OptionalValuer(params.AccessTokenType, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "access_token_expiry = "
	sqlText__ += vars__.CreatePlaceholder("access_token_expiry", converters.OptionalValuer(params.AccessTokenExpiry, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "version = version + 1, "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "WHERE id = "
	sqlText__ += vars__.CreatePlaceholder("id", converters.EntityIDValuer(params.ID))
	sqlText__ += " "
	sqlText__ += "RETURNING *; "

	var result__ Credential

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.TokenGrant, func(dst__ *[]byte) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.AccessTokenType, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.AccessTokenExpiry, func(dst__ *time.Time) sql.Scanner {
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

				case "owner_kind":
					targets__[i__] = &result__.OwnerKind

				case "owner_id":
					targets__[i__] = &result__.OwnerID

				case "name":
					targets__[i__] = &result__.Name

				case "method":
					targets__[i__] = &result__.Method

				case "metadata":
					targets__[i__] = &result__.Metadata

				case "token_grant":
					targets__[i__] = cvt__6

				case "access_token_type":
					targets__[i__] = cvt__7

				case "access_token_expiry":
					targets__[i__] = cvt__8

				case "version":
					targets__[i__] = &result__.Version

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

func (q *generatedCredentialQueries) UpsertCredential(ctx context.Context, params *UpsertCredentialParams) (*Credential, error) {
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

	sqlText__ += "INSERT INTO credential ( "
	sqlText__ += "owner_kind, "
	sqlText__ += "owner_id, "
	sqlText__ += "name, "
	sqlText__ += "method, "
	sqlText__ += "metadata, "
	sqlText__ += "token_grant, "
	sqlText__ += "access_token_type, "
	sqlText__ += "access_token_expiry, "
	sqlText__ += "version, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("owner_kind", params.OwnerKind)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("owner_id", params.OwnerID)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", params.Name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("method", params.Method)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("metadata", params.Metadata)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("token_grant", converters.OptionalValuer(params.TokenGrant, func(src__ []byte) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("access_token_type", converters.OptionalValuer(params.AccessTokenType, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("access_token_expiry", converters.OptionalValuer(params.AccessTokenExpiry, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "1, "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") ON CONFLICT (owner_kind, owner_id, name) DO UPDATE SET "
	sqlText__ += "method = "
	sqlText__ += vars__.CreatePlaceholder("method", params.Method)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "metadata = "
	sqlText__ += vars__.CreatePlaceholder("metadata", params.Metadata)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "token_grant = "
	sqlText__ += vars__.CreatePlaceholder("token_grant", converters.OptionalValuer(params.TokenGrant, func(src__ []byte) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "access_token_type = "
	sqlText__ += vars__.CreatePlaceholder("access_token_type", converters.OptionalValuer(params.AccessTokenType, func(src__ string) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "access_token_expiry = "
	sqlText__ += vars__.CreatePlaceholder("access_token_expiry", converters.OptionalValuer(params.AccessTokenExpiry, func(src__ time.Time) driver.Valuer {
		return basicValuer{src: src__}
	}))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "version = credential.version + 1, "
	sqlText__ += "updated_at = NOW() "
	sqlText__ += "RETURNING *; "

	var result__ Credential

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return &result__, buildErr
	}

	rowIter__ := q.db.Query(ctx, sqlText__, vars__.QueryArguments()...)

	cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__6 := converters.OptionalScanner(&result__.TokenGrant, func(dst__ *[]byte) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__7 := converters.OptionalScanner(&result__.AccessTokenType, func(dst__ *string) sql.Scanner {
		return basicScanner{dest: dst__}
	})

	cvt__8 := converters.OptionalScanner(&result__.AccessTokenExpiry, func(dst__ *time.Time) sql.Scanner {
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

				case "owner_kind":
					targets__[i__] = &result__.OwnerKind

				case "owner_id":
					targets__[i__] = &result__.OwnerID

				case "name":
					targets__[i__] = &result__.Name

				case "method":
					targets__[i__] = &result__.Method

				case "metadata":
					targets__[i__] = &result__.Metadata

				case "token_grant":
					targets__[i__] = cvt__6

				case "access_token_type":
					targets__[i__] = cvt__7

				case "access_token_expiry":
					targets__[i__] = cvt__8

				case "version":
					targets__[i__] = &result__.Version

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
