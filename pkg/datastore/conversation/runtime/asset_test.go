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
	"github.com/partite-ai/mesh/pkg/asset/blobstore/file"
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

// Deleting an asset with its bytes in the database deletes it at once. One
// with its bytes in the blob store keeps them until the retention worker
// reclaims it, which it is due for at once.
func TestDeletingABlobAssetLeavesItToBeReclaimed(t *testing.T) {
	ctx := t.Context()
	_, txDB := setupStore(t)
	blobDir := t.TempDir()
	blobs, err := file.New(blobDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	assets := runtime.NewAssetStore(txDB, blobs, 5)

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
	inline, blob := store("hi"), store("hello there")

	var due int
	_, err = tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		for _, id := range []string{inline, blob} {
			if err := assets.DeleteAsset(ctx, id); err != nil {
				return struct{}{}, err
			}
		}
		if _, err := assets.GetAsset(ctx, inline); !errors.Is(err, asset.ErrNotFound) {
			t.Errorf("the deleted asset kept in the database reads %v, want ErrNotFound", err)
		}
		if _, err := assets.GetAsset(ctx, blob); err != nil {
			t.Errorf("the deleted asset in the blob store reads %v before it is reclaimed", err)
		}
		reclaimable, err := convdb.NewAssetQueries(txDB).FindAssetsDueToBeReclaimed(ctx, time.Now(), 10)
		due = len(reclaimable)
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if due != 1 {
		t.Errorf("%d assets were due to be reclaimed, want the one in the blob store", due)
	}
}

// No resource may name an asset that is due to be reclaimed, since its blob
// may already be gone. One that isn't due yet may be named.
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
		return struct{}{}, assets.DeleteAsset(ctx, due.ID())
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
