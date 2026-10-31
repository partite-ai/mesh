package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
)

//go:embed */*.sql
var migrationsFS embed.FS

// assetsLinked is the migration that links the assets already stored into the
// conversations whose resources hold them.
const assetsLinked = 20261030000003

func Migrate(db *sql.DB, driverName string) error {
	provider, err := newProvider(db, driverName)
	if err != nil {
		return err
	}
	_, err = provider.Up(context.Background())
	return err
}

func newProvider(db *sql.DB, driverName string) (*goose.Provider, error) {
	if driverName != "sqlite" {
		return nil, fmt.Errorf("the conversation migrations are for sqlite, not %s", driverName)
	}
	files, err := fs.Sub(migrationsFS, driverName)
	if err != nil {
		return nil, err
	}
	store, err := database.NewStore(goose.DialectSQLite3, "goose_db_version_conversation")
	if err != nil {
		return nil, err
	}
	linkAssets := goose.NewGoMigration(assetsLinked, &goose.GoFunc{RunTx: linkAssets}, nil)
	return goose.NewProvider("", db, files, goose.WithStore(store), goose.WithGoMigrations(linkAssets))
}
