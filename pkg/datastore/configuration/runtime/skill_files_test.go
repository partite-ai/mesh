package runtime

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"

	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/transfer"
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
	blobs := blob.NewStore(db, configuration.NewBlobQueries(db), blobBackend, 4, transfer.NewService(transfer.NewMemGrantStore()), configuration.BlobContentStoreName)
	pond, err := blobs.PutBytes(ctx, []byte("An old silent pond"))
	if err != nil {
		t.Fatal(err)
	}
	// A file stored before the limit on a file's size may be larger than an
	// agent is given.
	large, err := blobs.PutBytes(ctx, []byte(strings.Repeat("a", skill.MaxFileSize+10)))
	if err != nil {
		t.Fatal(err)
	}
	files := configuration.NewSkillFileQueries(db)
	for path, blobID := range map[string]configuration.BlobID{"examples/pond.md": pond, "examples/large.md": large} {
		if _, err := files.CreateSkillFile(ctx, &configuration.SkillFileCreateParams{
			SkillID: created.ID, Path: path, BlobID: blobID,
		}); err != nil {
			t.Fatal(err)
		}
	}

	reader := localSkillFileReader{files, blobs}
	content, size, found, err := reader.ReadSkillFile(ctx, created.ID.ExternalRepresentation(), "examples/pond.md")
	if err != nil || !found || content != "An old silent pond" || size != 18 {
		t.Errorf("ReadSkillFile() = %q, %d, %v, %v", content, size, found, err)
	}
	content, size, _, err = reader.ReadSkillFile(ctx, created.ID.ExternalRepresentation(), "examples/large.md")
	if err != nil || len(content) != skill.MaxFileSize || size != skill.MaxFileSize+10 {
		t.Errorf("a large file = %d bytes, size %d, %v", len(content), size, err)
	}

	_, _, found, err = reader.ReadSkillFile(ctx, created.ID.ExternalRepresentation(), "examples/missing.md")
	if err != nil || found {
		t.Errorf("a missing file: found = %v, err = %v", found, err)
	}
}
