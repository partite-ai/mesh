package migrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"

	"github.com/partite-ai/mesh/pkg/credential"
)

const (
	MemorySource = "file::memory:?_foreign_keys=true"
	DriverName   = "sqlite3"
)

//go:embed */*.sql
var migrationsFS embed.FS

// credentialsMoved is the migration that moves the credentials out of the
// configuration database and drops the tables they were kept in.
const credentialsMoved = 20261013000001

// Migrate migrates the configuration database db. The credentials it kept
// are moved into credentialsDB, sealed with sealer. Both may be nil for a
// database that never kept any.
func Migrate(db *sql.DB, driverName string, credentialsDB *sql.DB, sealer credential.Sealer) error {
	provider, err := newProvider(db, driverName, credentialsDB, sealer)
	if err != nil {
		return err
	}
	_, err = provider.Up(context.Background())
	return err
}

func newProvider(db *sql.DB, driverName string, credentialsDB *sql.DB, sealer credential.Sealer) (*goose.Provider, error) {
	if driverName != "sqlite" {
		return nil, fmt.Errorf("the configuration migrations are for sqlite, not %s", driverName)
	}
	files, err := fs.Sub(migrationsFS, driverName)
	if err != nil {
		return nil, err
	}
	store, err := database.NewStore(goose.DialectSQLite3, "goose_db_version_configuration")
	if err != nil {
		return nil, err
	}
	moveCredentials := goose.NewGoMigration(credentialsMoved, &goose.GoFunc{
		RunTx: func(ctx context.Context, tx *sql.Tx) error {
			return moveCredentials(ctx, tx, credentialsDB, sealer)
		},
	}, nil)
	digestArtifacts := goose.NewGoMigration(particleArtifactsDigested, &goose.GoFunc{RunTx: digestParticleArtifacts}, nil)
	return goose.NewProvider("", db, files, goose.WithStore(store), goose.WithGoMigrations(moveCredentials, digestArtifacts))
}

// moveCredentials moves the credentials into credentialsDB and commits them
// there, then drops the old tables in tx. If tx then fails to commit, the
// credentials are in both places, and the next run writes them again.
func moveCredentials(ctx context.Context, tx *sql.Tx, credentialsDB *sql.DB, sealer credential.Sealer) error {
	old, err := readOldCredentials(ctx, tx)
	if err != nil {
		return err
	}
	if !old.Empty() {
		if credentialsDB == nil || sealer == nil {
			return errors.New("the configuration database holds credentials, and there is no credential database to move them to")
		}
		credentialsTx, err := credentialsDB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := old.Write(ctx, credentialsTx, sealer); err != nil {
			credentialsTx.Rollback()
			return err
		}
		if err := credentialsTx.Commit(); err != nil {
			return err
		}
		if err := old.StripProviderConfigs(ctx, tx); err != nil {
			return err
		}
	}

	for _, statement := range []string{
		"DROP TRIGGER IF EXISTS update_mcp_connection_http_settings_clear_authentication",
		"DROP TABLE IF EXISTS mcp_connection_oauth_client",
		"DROP TABLE IF EXISTS mcp_connection_oauth_tokens",
		"DROP TABLE IF EXISTS mcp_connection_basic_credentials",
		"DROP TABLE IF EXISTS mcp_connection_header_credentials",
		"DROP TABLE IF EXISTS particle_credential_secret",
		"DROP TABLE IF EXISTS particle_credential",
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
