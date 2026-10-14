// Generated source. DO NOT EDIT
package credential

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

type CredentialSecretQueries struct {
	*generatedCredentialSecretQueries
}

func NewCredentialSecretQueries(db modelg.DB) CredentialSecretQueries {
	return CredentialSecretQueries{&generatedCredentialSecretQueries{db}}
}

type generatedCredentialSecretQueries struct {
	db modelg.DB
}

func (q *generatedCredentialSecretQueries) getDb() modelg.DB {
	return q.db
}

var _ credentialSecretQueries = (*generatedCredentialSecretQueries)(nil)

func (q *generatedCredentialSecretQueries) DeleteCredentialSecret(ctx context.Context, credentialID CredentialID, role string) error {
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

	sqlText__ += "DELETE FROM credential_secret "
	sqlText__ += "WHERE credential_id = "
	sqlText__ += vars__.CreatePlaceholder("credential_id", converters.EntityIDValuer(credentialID))
	sqlText__ += " "
	sqlText__ += "AND role = "
	sqlText__ += vars__.CreatePlaceholder("role", role)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedCredentialSecretQueries) DeleteCredentialSecrets(ctx context.Context, credentialID CredentialID) error {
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

	sqlText__ += "DELETE FROM credential_secret "
	sqlText__ += "WHERE credential_id = "
	sqlText__ += vars__.CreatePlaceholder("credential_id", converters.EntityIDValuer(credentialID))
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}

func (q *generatedCredentialSecretQueries) FindCredentialSecrets(ctx context.Context, credentialID CredentialID) ([]*CredentialSecret, error) {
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

	sqlText__ += "SELECT credential_id, role, value "
	sqlText__ += "FROM credential_secret "
	sqlText__ += "WHERE credential_id = "
	sqlText__ += vars__.CreatePlaceholder("credential_id", converters.EntityIDValuer(credentialID))
	sqlText__ += " "
	sqlText__ += "ORDER BY role; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*CredentialSecret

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

		var result__ CredentialSecret

		cvt__0 := converters.EntityIDScanner(&result__.CredentialID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "credential_id":
				targets__[i__] = cvt__0

			case "role":
				targets__[i__] = &result__.Role

			case "value":
				targets__[i__] = &result__.Value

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

func (q *generatedCredentialSecretQueries) GetCredentialSecret(ctx context.Context, credentialID CredentialID, role string) ([]byte, error) {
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

	sqlText__ += "SELECT value "
	sqlText__ += "FROM credential_secret "
	sqlText__ += "WHERE credential_id = "
	sqlText__ += vars__.CreatePlaceholder("credential_id", converters.EntityIDValuer(credentialID))
	sqlText__ += " "
	sqlText__ += "AND role = "
	sqlText__ += vars__.CreatePlaceholder("role", role)
	sqlText__ += " "
	sqlText__ += "; "

	var result__ []byte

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

func (q *generatedCredentialSecretQueries) UpsertCredentialSecret(ctx context.Context, credentialID CredentialID, role string, value []byte) error {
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

	sqlText__ += "INSERT INTO credential_secret ( "
	sqlText__ += "credential_id, "
	sqlText__ += "role, "
	sqlText__ += "value "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("credential_id", converters.EntityIDValuer(credentialID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("role", role)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += ") ON CONFLICT (credential_id, role) DO UPDATE SET "
	sqlText__ += "value = "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += "; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
