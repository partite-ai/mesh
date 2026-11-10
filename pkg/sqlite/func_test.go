package sqlite

import (
	"strings"
	"testing"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// A search uses its first 8 words, within its first 200 characters.
func TestSearchQueryUsesTheStartOfTheSearch(t *testing.T) {
	conn, err := sqlite.OpenConn(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := RegisterCustomFunctions(conn); err != nil {
		t.Fatal(err)
	}
	searchQuery := func(search string) string {
		t.Helper()
		var out string
		err := sqlitex.Execute(conn, `SELECT partite_search_query(?)`, &sqlitex.ExecOptions{
			Args:       []any{search},
			ResultFunc: func(stmt *sqlite.Stmt) error { out = stmt.ColumnText(0); return nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	for search, want := range map[string]string{
		`agent  "router"`: `"agent ""router""" *`,
		"one two three four five six seven eight nine ten": `"one two three four five six seven eight" *`,
		strings.Repeat("é", 250):                           `"` + strings.Repeat("é", 200) + `" *`,
	} {
		if got := searchQuery(search); got != want {
			t.Errorf("partite_search_query(%.40q) = %.60q, want %.60q", search, got, want)
		}
	}
}
