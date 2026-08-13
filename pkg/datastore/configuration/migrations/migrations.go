package migrations

import (
	"database/sql"
	"embed"

	"github.com/pressly/goose/v3"
)

const (
	MemorySource = "file::memory:?_foreign_keys=true"
	DriverName   = "sqlite3"
)

//go:embed */*.sql
var migrationsFS embed.FS

func Migrate(db *sql.DB, driverName string) error {
	goose.SetTableName("goose_db_version_configuration")
	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect(driverName); err != nil {
		return err
	}

	if err := goose.Up(db, driverName); err != nil {
		return err
	}

	return nil
}
