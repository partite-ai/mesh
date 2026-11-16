package runtime_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
)

// countBlobs returns how many files the blob store's folder holds.
func countBlobs(t *testing.T, dir string) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			count++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

// An asset of at most the inline size is kept in the database, and a larger
// one in the blob store. Both read back with their bytes.
func TestSmallAssetsStayInTheDatabase(t *testing.T) {
	ctx := t.Context()
	_, txDB := setupStore(t)
	blobDir := t.TempDir()
	blobs, err := file.New(blobDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	assets := runtime.NewAssetStore(txDB, blobs, 5)

	for _, tc := range []struct {
		content string
		blobs   int
	}{
		{"", 0},
		{"hello", 0},
		{"hello!", 1},
	} {
		id, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (string, error) {
			stored, err := assets.StoreAsset(ctx, &asset.AssetInfo{
				ContentType: "text/plain",
				Size:        int64(len(tc.content)),
				Body:        strings.NewReader(tc.content),
			})
			if err != nil {
				return "", err
			}
			return stored.ID(), nil
		})
		if err != nil {
			t.Fatalf("store %q: %v", tc.content, err)
		}
		if got := countBlobs(t, blobDir); got != tc.blobs {
			t.Errorf("after storing %q the blob store holds %d blobs, want %d", tc.content, got, tc.blobs)
		}

		got, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (string, error) {
			found, err := assets.GetAsset(ctx, id)
			if err != nil {
				return "", err
			}
			rc, err := found.Open(ctx)
			if err != nil {
				return "", err
			}
			defer rc.Close()
			data, err := io.ReadAll(rc)
			return string(data), err
		})
		if err != nil {
			t.Fatalf("read %q: %v", tc.content, err)
		}
		if got != tc.content {
			t.Errorf("read %q, want %q", got, tc.content)
		}
	}
}

// The blob of an asset stored in a transaction that rolls back is deleted.
func TestARolledBackAssetLeavesNoBlob(t *testing.T) {
	ctx := t.Context()
	_, txDB := setupStore(t)
	blobDir := t.TempDir()
	blobs, err := file.New(blobDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	assets := runtime.NewAssetStore(txDB, blobs, 0)

	refused := errors.New("refused")
	_, err = tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		if _, err := assets.StoreAsset(ctx, &asset.AssetInfo{ContentType: "text/plain", Size: 5, Body: strings.NewReader("hello")}); err != nil {
			return struct{}{}, err
		}
		if got := countBlobs(t, blobDir); got != 1 {
			t.Errorf("before the rollback the blob store holds %d blobs, want 1", got)
		}
		return struct{}{}, refused
	})
	if !errors.Is(err, refused) {
		t.Fatal(err)
	}
	if got := countBlobs(t, blobDir); got != 0 {
		t.Errorf("after the rollback the blob store holds %d blobs, want none", got)
	}
}

// An asset kept in the database is refused when its body holds more or fewer
// bytes than its size.
func TestASmallAssetMustHoldItsSize(t *testing.T) {
	ctx := t.Context()
	_, txDB := setupStore(t)
	blobs, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	assets := runtime.NewAssetStore(txDB, blobs, 64)

	for _, content := range []string{"hell", "hello!"} {
		_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (asset.Asset, error) {
			return assets.StoreAsset(ctx, &asset.AssetInfo{
				ContentType: "text/plain",
				Size:        5,
				Body:        strings.NewReader(content),
			})
		})
		if err == nil {
			t.Errorf("an asset of size 5 holding %q was stored", content)
		}
	}
}

// Deleting an asset deletes its blob in the same transaction. Content kept in
// the blob store is queued, and stays there until the cleanup deletes it. A
// delete that rolls back queues nothing.
func TestDeletingAnAssetQueuesItsContent(t *testing.T) {
	ctx := t.Context()
	_, txDB := setupStore(t)
	blobDir := t.TempDir()
	blobs, err := file.New(blobDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	assets := runtime.NewAssetStore(txDB, blobs, 5)
	queue := convdb.NewBlobQueries(txDB)
	queued := func() int {
		t.Helper()
		pending, err := tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*blob.PendingDelete, error) {
			return queue.FindPendingDeletes(ctx, time.Now().Add(time.Hour), 10)
		})
		if err != nil {
			t.Fatal(err)
		}
		return len(pending)
	}

	store := func(content string) string {
		t.Helper()
		id, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (string, error) {
			stored, err := assets.StoreAsset(ctx, &asset.AssetInfo{ContentType: "text/plain", Size: int64(len(content)), Body: strings.NewReader(content)})
			if err != nil {
				return "", err
			}
			return stored.ID(), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	inline, external := store("hi"), store("hello there")
	deleteBoth := func(ctx context.Context) error {
		for _, id := range []string{inline, external} {
			if err := assets.DeleteAsset(ctx, id); err != nil {
				return err
			}
		}
		return nil
	}

	refused := errors.New("refused")
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		if err := deleteBoth(ctx); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, refused
	}); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	if got := queued(); got != 0 {
		t.Errorf("a delete that rolled back queued %d blobs", got)
	}

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, deleteBoth(ctx)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		for _, id := range []string{inline, external} {
			if _, err := assets.GetAsset(ctx, id); !errors.Is(err, asset.ErrNotFound) {
				t.Errorf("the deleted asset %s reads %v, want ErrNotFound", id, err)
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, kept := queued(), countBlobs(t, blobDir); got != 1 || kept != 1 {
		t.Errorf("%d blobs queued and %d left in the blob store, want the one blob queued and kept", got, kept)
	}

	if err := blob.NewCleanup(txDB, queue, blobs).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if got, kept := queued(), countBlobs(t, blobDir); got != 0 || kept != 0 {
		t.Errorf("after the cleanup %d blobs are queued and %d left in the blob store, want none", got, kept)
	}
}

// No resource may name an asset that is due to be reclaimed, since it may
// already be deleted. One that isn't due yet may be named.
func TestNoResourceNamesAnAssetDueToBeReclaimed(t *testing.T) {
	ctx := t.Context()
	cs, txDB, assets := setupStoreWithAssets(t)

	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "mesh-1", "v1")
	})
	if err != nil {
		t.Fatal(err)
	}
	var due, notDue asset.Asset
	_, err = tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		for _, stored := range []*asset.Asset{&due, &notDue} {
			*stored, err = assets.StoreAsset(ctx, &asset.AssetInfo{ContentType: "text/plain", Size: 2, Body: strings.NewReader("hi")})
			if err != nil {
				return struct{}{}, err
			}
		}
		dueID, err := common.ParseID[convdb.Asset](due.ID())
		if err != nil {
			return struct{}{}, err
		}
		// An asset stored now is due a day later. This one is made due now.
		_, err = txDB.Exec(ctx, "UPDATE conversation_asset_unlinked SET reclaim_at = NOW() WHERE asset_id = ?", int64(dueID))
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		stored  asset.Asset
		refused bool
	}{
		{due, true},
		{notDue, false},
	} {
		_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (resource.Handle, error) {
			return conv.AddResource(ctx, resource.NewFile(tc.stored))
		})
		if refused := err != nil; refused != tc.refused {
			t.Errorf("naming asset %s: %v, want refused %v", tc.stored.ID(), err, tc.refused)
		}
	}
}
