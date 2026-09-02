// Generated source. DO NOT EDIT
package configuration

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

type ParticleCredentialSecretQueries struct {
	*generatedParticleCredentialSecretQueries
}

func NewParticleCredentialSecretQueries(db modelg.DB) ParticleCredentialSecretQueries {
	return ParticleCredentialSecretQueries{&generatedParticleCredentialSecretQueries{db}}
}

type generatedParticleCredentialSecretQueries struct {
	db modelg.DB
}

func (q *generatedParticleCredentialSecretQueries) getDb() modelg.DB {
	return q.db
}

var _ particleCredentialSecretQueries = (*generatedParticleCredentialSecretQueries)(nil)

func (q *generatedParticleCredentialSecretQueries) DeleteAllParticleCredentialSecrets(ctx context.Context, installedParticleID InstalledParticleID, name string) error {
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

	sqlText__ += "DELETE FROM particle_credential_secret "
	sqlText__ += "WHERE installed_particle_id = "
	sqlText__ += vars__.CreatePlaceholder("installed_particle_id", converters.EntityIDValuer(installedParticleID))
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

func (q *generatedParticleCredentialSecretQueries) DeleteParticleCredentialSecret(ctx context.Context, installedParticleID InstalledParticleID, name string, role string) error {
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

	sqlText__ += "DELETE FROM particle_credential_secret "
	sqlText__ += "WHERE installed_particle_id = "
	sqlText__ += vars__.CreatePlaceholder("installed_particle_id", converters.EntityIDValuer(installedParticleID))
	sqlText__ += " "
	sqlText__ += "AND name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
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

func (q *generatedParticleCredentialSecretQueries) FindParticleCredentialSecrets(ctx context.Context, installedParticleID InstalledParticleID, name string) ([]*ParticleCredentialSecret, error) {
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

	sqlText__ += "SELECT id, installed_particle_id, name, role, value, created_at, updated_at "
	sqlText__ += "FROM particle_credential_secret "
	sqlText__ += "WHERE installed_particle_id = "
	sqlText__ += vars__.CreatePlaceholder("installed_particle_id", converters.EntityIDValuer(installedParticleID))
	sqlText__ += " "
	sqlText__ += "AND name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += "ORDER BY role; "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return nil, buildErr
	}

	var allRows__ []*ParticleCredentialSecret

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

		var result__ ParticleCredentialSecret

		cvt__0 := converters.EntityIDScanner(&result__.ID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		cvt__1 := converters.EntityIDScanner(&result__.InstalledParticleID, func(dst__ *int64) sql.Scanner {
			return basicScanner{dest: dst__}
		})

		for i__, colName__ := range cols__ {
			switch colName__ {

			case "id":
				targets__[i__] = cvt__0

			case "installed_particle_id":
				targets__[i__] = cvt__1

			case "name":
				targets__[i__] = &result__.Name

			case "role":
				targets__[i__] = &result__.Role

			case "value":
				targets__[i__] = &result__.Value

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

func (q *generatedParticleCredentialSecretQueries) GetParticleCredentialSecret(ctx context.Context, installedParticleID InstalledParticleID, name string, role string) ([]byte, error) {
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
	sqlText__ += "FROM particle_credential_secret "
	sqlText__ += "WHERE installed_particle_id = "
	sqlText__ += vars__.CreatePlaceholder("installed_particle_id", converters.EntityIDValuer(installedParticleID))
	sqlText__ += " "
	sqlText__ += "AND name = "
	sqlText__ += vars__.CreatePlaceholder("name", name)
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

func (q *generatedParticleCredentialSecretQueries) UpsertParticleCredentialSecret(ctx context.Context, installedParticleID InstalledParticleID, name string, role string, value []byte) error {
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

	sqlText__ += "INSERT INTO particle_credential_secret ( "
	sqlText__ += "installed_particle_id, "
	sqlText__ += "name, "
	sqlText__ += "role, "
	sqlText__ += "value, "
	sqlText__ += "created_at, "
	sqlText__ += "updated_at "
	sqlText__ += ") VALUES ( "
	sqlText__ += vars__.CreatePlaceholder("installed_particle_id", converters.EntityIDValuer(installedParticleID))
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("name", name)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("role", role)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "NOW(), "
	sqlText__ += "NOW() "
	sqlText__ += ") ON CONFLICT (installed_particle_id, name, role) DO UPDATE SET "
	sqlText__ += "value = "
	sqlText__ += vars__.CreatePlaceholder("value", value)
	sqlText__ += " "
	sqlText__ += ", "
	sqlText__ += "updated_at = NOW(); "

	if buildErr := errors.Join(queryBuildErrs__...); buildErr != nil {
		return buildErr
	}
	_, err__ := q.db.Exec(ctx, sqlText__, vars__.QueryArguments()...)
	return err__

}
