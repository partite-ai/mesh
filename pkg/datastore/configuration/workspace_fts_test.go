package configuration_test

import (
	"context"
	"database/sql"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

// TestWorkspaceFTSQuery exercises FindAllWorkspaces via the FTS5
// virtual table that backs the workspaces(query: ...) GraphQL list.
// The resolver itself is thin glue around this query — the field
// selection and connection-building it does requires a real graphql
// request context, but the FTS path that determines which rows come
// back is exercised directly here.
func TestWorkspaceFTSQuery(t *testing.T) {
	ctx := context.Background()
	txDB := setup(t)
	q := configuration.NewWorkspaceQueries(txDB)

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		for _, name := range []string{"uploads", "memory store", "logs cache"} {
			if _, err := q.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
				Name:  name,
				Scope: configuration.WorkspaceScopeGlobal,
			}); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	cases := []struct {
		name      string
		query     optional.Optional[string]
		wantCount int
		wantNames []string
	}{
		{
			name:      "no filter returns all",
			wantCount: 3,
			wantNames: []string{"logs cache", "memory store", "uploads"},
		},
		{
			name:      "exact term hits one",
			query:     optional.Of("uploads"),
			wantCount: 1,
			wantNames: []string{"uploads"},
		},
		{
			name:      "stem hit on 'logs'",
			query:     optional.Of("logs"),
			wantCount: 1,
			wantNames: []string{"logs cache"},
		},
		{
			name:      "no hit returns empty",
			query:     optional.Of("nothingmatchesthis"),
			wantCount: 0,
			wantNames: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
				gotCount, err := q.FindAllWorkspacesCount(ctx, tc.query)
				if err != nil {
					return struct{}{}, err
				}
				if gotCount != tc.wantCount {
					t.Errorf("count: got %d, want %d", gotCount, tc.wantCount)
				}

				page := &common.OrderByPageSearchParameters[string, configuration.SortColumn]{
					Limit:   optional.Of(10),
					Query:   tc.query,
					Order:   common.OrderAsc,
					OrderBy: optional.Of(configuration.SortColumnName),
				}
				rows, err := q.FindAllWorkspaces(ctx, page)
				if err != nil {
					return struct{}{}, err
				}
				if got := len(rows); got != tc.wantCount {
					t.Errorf("rows: got %d, want %d", got, tc.wantCount)
				}
				gotNames := make([]string, 0, len(rows))
				for _, r := range rows {
					gotNames = append(gotNames, r.Row.Name)
				}
				if !sliceEq(gotNames, tc.wantNames) {
					t.Errorf("names: got %v, want %v", gotNames, tc.wantNames)
				}
				return struct{}{}, nil
			}); err != nil {
				t.Fatalf("query: %v", err)
			}
		})
	}
}

func setup(t *testing.T) *tx.DB {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/fts.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := confmigrations.Migrate(migrator, "sqlite", nil, nil); err != nil {
		t.Fatalf("conf migrate: %v", err)
	}
	migrator.Close()

	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize: 4,
		PrepareConn: pkgsqlite.InitConnection(
			pkgsqlite.ConfigureConnection,
			pkgsqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	return tx.NewDB(txp)
}

func sliceEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
