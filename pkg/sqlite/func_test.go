package sqlite

import (
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/modelg"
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

// SQL compares times as text. On a host in a zone with daylight saving, a time
// from before the clocks go back must still sort before one from after, and
// NOW() must write the same way modelg binds a time.
func TestTimesCompareInOrderAcrossAFallBack(t *testing.T) {
	losAngeles, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Local
	time.Local = losAngeles
	t.Cleanup(func() { time.Local = local })

	pool, err := sqlitex.NewPool("file:"+t.TempDir()+"/times.db", sqlitex.PoolOptions{PoolSize: 1, PrepareConn: InitConnection(RegisterCustomFunctions)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })

	// 01:40 PDT, then 01:05 PST once the clocks have gone back, 25 minutes
	// later.
	before := time.Date(2026, 11, 1, 8, 40, 0, 0, time.UTC).In(losAngeles)
	after := time.Date(2026, 11, 1, 9, 5, 0, 0, time.UTC).In(losAngeles)
	for row, err := range modelg.NewSqliteDB(pool).Query(t.Context(), `SELECT ? < ?, NOW()`, before, after) {
		if err != nil {
			t.Fatal(err)
		}
		var inOrder int64
		var now string
		if err := row.Scan(&inOrder, &now); err != nil {
			t.Fatal(err)
		}
		if inOrder != 1 {
			t.Errorf("%s sorts after %s", before, after)
		}
		if !strings.HasSuffix(now, "+00:00") {
			t.Errorf("NOW() = %s, want a time in UTC", now)
		}
	}
}
