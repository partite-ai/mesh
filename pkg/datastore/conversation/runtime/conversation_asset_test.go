package runtime_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// A conversation reads only the assets linked to it, and linking an asset
// twice does nothing.
func TestConversationReadsLinkedAssets(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)

	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		linked, err := cs.NewConversation(ctx, "mesh-1", "v1")
		if err != nil {
			return struct{}{}, err
		}
		other, err := cs.NewConversation(ctx, "mesh-1", "v1")
		if err != nil {
			return struct{}{}, err
		}
		stored, err := runtime.NewAssetStore(txDB).StoreAsset(ctx, &asset.AssetInfo{
			ContentType: "image/png",
			Size:        1,
			Body:        bytes.NewReader([]byte{0}),
		})
		if err != nil {
			return struct{}{}, err
		}

		if _, err := linked.GetAsset(ctx, stored.ID()); !errors.Is(err, asset.ErrNotFound) {
			t.Errorf("before linking: err = %v, want ErrNotFound", err)
		}
		for range 2 {
			if err := linked.LinkAsset(ctx, stored.ID()); err != nil {
				return struct{}{}, err
			}
		}
		if _, err := linked.GetAsset(ctx, stored.ID()); err != nil {
			t.Errorf("linked conversation: %v", err)
		}
		if _, err := other.GetAsset(ctx, stored.ID()); !errors.Is(err, asset.ErrNotFound) {
			t.Errorf("other conversation: err = %v, want ErrNotFound", err)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
