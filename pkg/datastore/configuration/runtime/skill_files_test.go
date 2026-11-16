package runtime

import (
	"context"
	"database/sql"
	"sync"
	"testing"

	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"

	_ "modernc.org/sqlite"
)

var registerStdlibOnce sync.Once

// migratedTestDB is a configuration database in a temporary file, migrated to
// the current schema.
func migratedTestDB(t *testing.T) *tx.DB {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/configuration.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := confmigrations.Migrate(migrator, "sqlite", nil, nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	migrator.Close()

	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize: 2,
		PrepareConn: pkgsqlite.InitConnection(
			pkgsqlite.ConfigureConnection,
			pkgsqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
}

// A file is read from its blob when the agent asks for it, and a path the
// skill has no file at is reported as not found rather than as an error. The
// file's content is larger than the blob store keeps in the database, so it
// is read from the blob store.
func TestLocalSkillFileReaderReadsOneFile(t *testing.T) {
	db := migratedTestDB(t)
	ctx, _, done, err := db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	created, err := configuration.NewSkillQueries(db).CreateSkill(ctx, &configuration.SkillCreateParams{
		Name: "haiku", Description: "Write haiku.", Instructions: "Five, seven, five.",
	})
	if err != nil {
		t.Fatal(err)
	}
	blobBackend, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer blobBackend.Close()
	blobs := blob.NewStore(db, configuration.NewBlobQueries(db), blobBackend, 4)
	pond, err := blobs.PutBytes(ctx, []byte("An old silent pond"))
	if err != nil {
		t.Fatal(err)
	}
	files := configuration.NewSkillFileQueries(db)
	if _, err := files.CreateSkillFile(ctx, &configuration.SkillFileCreateParams{
		SkillID: created.ID, Path: "examples/pond.md", BlobID: pond,
	}); err != nil {
		t.Fatal(err)
	}

	reader := localSkillFileReader{files, blobs}
	content, found, err := reader.ReadSkillFile(ctx, created.ID.ExternalRepresentation(), "examples/pond.md")
	if err != nil || !found || content != "An old silent pond" {
		t.Errorf("ReadSkillFile() = %q, %v, %v", content, found, err)
	}

	_, found, err = reader.ReadSkillFile(ctx, created.ID.ExternalRepresentation(), "examples/missing.md")
	if err != nil || found {
		t.Errorf("a missing file: found = %v, err = %v", found, err)
	}
}
