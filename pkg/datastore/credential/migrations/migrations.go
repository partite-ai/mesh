package migrations

import (
	"database/sql"
	"embed"

	"github.com/pressly/goose/v3"
)

//go:embed */*.sql
var migrationsFS embed.FS

func Migrate(db *sql.DB, driverName string) error {
	goose.SetTableName("goose_db_version_credential")
	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect(driverName); err != nil {
		return err
	}
	return goose.Up(db, driverName)
}
