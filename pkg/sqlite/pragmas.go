package sqlite

import (
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

func ConfigureConnection(conn *sqlite.Conn) error {
	if err := sqlitex.Execute(conn, "pragma journal_mode = WAL;", nil); err != nil {
		return err
	}
	if err := sqlitex.Execute(conn, "pragma synchronous = normal;", nil); err != nil {
		return err
	}

	if err := sqlitex.Execute(conn, "pragma foreign_keys = ON;", nil); err != nil {
		return err
	}
	if err := sqlitex.Execute(conn, "pragma recursive_triggers = ON;", nil); err != nil {
		return err
	}

	return nil
}
