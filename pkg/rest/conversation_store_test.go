package rest

import (
	"database/sql"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/transfer"
	"github.com/partite-ai/modelg"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

func setupConversationStore(t *testing.T) (*runtime.ConversationStore, *tx.DB) {
	t.Helper()
	store, db, _ := setupConversationStoreWithAssets(t, t.TempDir())
	return store, db
}

// setupConversationStoreWithAssets returns a conversation store and the asset
// store it opens assets with, which keeps their bytes in blobDir.
func setupConversationStoreWithAssets(t *testing.T, blobDir string) (*runtime.ConversationStore, *tx.DB, *runtime.AssetStore) {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/conv.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatal(err)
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
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })

	txp := pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool))
	txDB := tx.NewDB(txp)
	blobs, err := file.New(blobDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	assets := runtime.NewAssetStore(txDB, blob.NewStore(txDB, convdb.NewBlobQueries(txDB), blobs, 0, transfer.NewService(transfer.NewMemGrantStore()), convdb.BlobContentStoreName))
	return runtime.NewConversationStore(txDB, txp.ChangeNotifier(), assets), txDB, assets
}
