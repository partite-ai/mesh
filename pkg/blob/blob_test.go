package blob_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/transfer"
)

var registerStdlibOnce sync.Once

// newStore is a blob store over the conversation datastore's blobs in a
// temporary database, keeping content of more than 4 bytes in files, and the
// transfer service that serves its URLs, keeping grants in grants.
func newStore(t *testing.T, grants transfer.GrantStore) (*blob.Store[convdb.BlobID], *tx.DB, *file.Store, *transfer.Service) {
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
		PoolSize:    2,
		PrepareConn: pkgsqlite.InitConnection(pkgsqlite.ConfigureConnection, pkgsqlite.RegisterCustomFunctions),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	db := tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
	backend, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { backend.Close() })
	transfers := transfer.NewService(grants)
	store := blob.NewStore(db, convdb.NewBlobQueries(db), backend, 4, transfers, convdb.BlobContentStoreName)
	transfers.Register(convdb.BlobContentStoreName, blob.NewContentStore(store))
	return store, db, backend, transfers
}

func digestOf(content string) string {
	digest := sha256.Sum256([]byte(content))
	return hex.EncodeToString(digest[:])
}

// A claim makes a pending blob the content of a new record, copied into a blob
// of its own in the backend however small it is, and returns its SHA-256. The
// pending blob is deleted once the claim commits.
func TestAClaimMakesAPendingBlobARecord(t *testing.T) {
	ctx := t.Context()
	for _, content := range []string{"hi", "hello there"} {
		store, db, backend, _ := newStore(t, transfer.NewMemGrantStore())
		if err := backend.PutPendingBlob(ctx, "up1", strings.NewReader(content), int64(len(content)), optional.Uninitialized[string]()); err != nil {
			t.Fatal(err)
		}
		type claimed struct {
			id     convdb.BlobID
			digest string
		}
		got, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (claimed, error) {
			id, digest, err := store.Claim(ctx, "up1", 100)
			return claimed{id, digest}, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.digest != digestOf(content) {
			t.Errorf("%q: digest %s, want %s", content, got.digest, digestOf(content))
		}
		// The record names content in the backend, not content of its own.
		type stored struct {
			key  sql.NullString
			size int64
		}
		row, err := tx.DoTx(ctx, db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (stored, error) {
			var row stored
			for r, err := range db.Query(ctx, "SELECT blob_key, size FROM conversation_blob") {
				if err != nil {
					return row, err
				}
				if err := r.Scan(&row.key, &row.size); err != nil {
					return row, err
				}
			}
			return row, nil
		})
		if err != nil || !row.key.Valid || row.size != int64(len(content)) {
			t.Fatalf("%q: record %+v, %v; want %d bytes in the backend", content, row, err, len(content))
		}
		opened, err := backend.OpenBlob(ctx, row.key.String)
		if err != nil {
			t.Fatal(err)
		}
		read, _ := io.ReadAll(opened)
		opened.Close()
		if string(read) != content {
			t.Errorf("%q: read %q", content, read)
		}
		if _, _, err := backend.OpenPendingBlob(ctx, "up1"); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%q: the claimed pending blob opens with %v, want ErrNotFound", content, err)
		}
	}
}

// A claim that rolls back keeps the pending blob, to be claimed again, and
// leaves no copy of it.
func TestAClaimThatRollsBackKeepsThePendingBlob(t *testing.T) {
	ctx := t.Context()
	store, db, backend, _ := newStore(t, transfer.NewMemGrantStore())
	if err := backend.PutPendingBlob(ctx, "up1", strings.NewReader("hello there"), 11, optional.Uninitialized[string]()); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	var copied string
	if _, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		if _, _, err := store.Claim(ctx, "up1", 100); err != nil {
			return struct{}{}, err
		}
		for row, err := range db.Query(ctx, "SELECT blob_key FROM conversation_blob") {
			if err != nil {
				return struct{}{}, err
			}
			if err := row.Scan(&copied); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, refused
	}); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	pending, _, err := backend.OpenPendingBlob(ctx, "up1")
	if err != nil {
		t.Errorf("the pending blob is gone after the claim rolled back: %v", err)
	} else {
		pending.Close()
	}
	if _, err := backend.OpenBlob(ctx, copied); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("the copy %q opens with %v after the claim rolled back, want ErrNotFound", copied, err)
	}
}

// A released pending blob is deleted once the release commits, and kept when
// it rolls back.
func TestAReleasedPendingBlobIsDeletedOnCommit(t *testing.T) {
	ctx := t.Context()
	store, db, backend, _ := newStore(t, transfer.NewMemGrantStore())
	if err := backend.PutPendingBlob(ctx, "up1", strings.NewReader("hello there"), 11, optional.Uninitialized[string]()); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if _, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		if err := store.ReleasePending(ctx, "up1"); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, refused
	}); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	pending, _, err := backend.OpenPendingBlob(ctx, "up1")
	if err != nil {
		t.Fatalf("the pending blob is gone after the release rolled back: %v", err)
	}
	pending.Close()

	if _, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, store.ReleasePending(ctx, "up1")
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := backend.OpenPendingBlob(ctx, "up1"); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("the released pending blob opens with %v, want ErrNotFound", err)
	}
}

// A claim, or a limited read, of more than the limit is refused.
func TestContentOverTheLimitIsRefused(t *testing.T) {
	ctx := t.Context()
	store, db, backend, _ := newStore(t, transfer.NewMemGrantStore())
	if err := backend.PutPendingBlob(ctx, "up1", strings.NewReader("hello there"), 11, optional.Uninitialized[string]()); err != nil {
		t.Fatal(err)
	}
	_, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		_, _, err := store.Claim(ctx, "up1", 10)
		return struct{}{}, err
	})
	if !errors.Is(err, blob.ErrTooLarge) {
		t.Errorf("claiming 11 bytes with a limit of 10 = %v, want ErrTooLarge", err)
	}

	_, err = tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
		id, err := store.PutBytes(ctx, []byte("hello there"))
		if err != nil {
			return struct{}{}, err
		}
		_, err = store.ReadLimited(ctx, id, 10)
		return struct{}{}, err
	})
	if !errors.Is(err, blob.ErrTooLarge) {
		t.Errorf("reading 11 bytes with a limit of 10 = %v, want ErrTooLarge", err)
	}
}

// Content in the database, and content in files, opens as a RangeReader.
func TestContentOpensAsARangeReader(t *testing.T) {
	ctx := t.Context()
	store, db, _, _ := newStore(t, transfer.NewMemGrantStore())
	for _, content := range []string{"0123", "0123456789"} {
		_, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (struct{}, error) {
			id, err := store.PutBytes(ctx, []byte(content))
			if err != nil {
				return struct{}{}, err
			}
			opened, size, err := store.Open(ctx, id)
			if err != nil {
				return struct{}{}, err
			}
			defer opened.Close()
			reader, ok := opened.(blob.RangeReader)
			if !ok || size != int64(len(content)) {
				t.Fatalf("%q: a %T of %d bytes, want a RangeReader", content, opened, size)
			}
			got := make([]byte, 3)
			if n, err := reader.ReadAt(got, 1); n != 3 || err != nil || string(got) != content[1:4] {
				t.Errorf("%q: ReadAt(3, 1) = %d %q %v", content, n, got, err)
			}
			return struct{}{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
