package conversation

import (
	"context"
	"time"

	"github.com/partite-ai/modelg"
)

// CreateAsset stores an asset and lists it as unlinked, to be reclaimed a day
// after it was stored unless a resource names it first. An asset is stored
// before the resource that names it is added, which a call resumed later can
// do well after.
func (q AssetQueries) CreateAsset(ctx context.Context, params *AssetCreateParams) (*Asset, error) {
	created, err := q.createAsset(ctx, params)
	if err != nil {
		return nil, err
	}
	if err := q.insertUnlinkedAsset(ctx, created.ID, time.Now().Add(24*time.Hour)); err != nil {
		return nil, err
	}
	return created, nil
}

// DeleteAsset deletes an asset with its bytes in the database. One with its
// bytes in the blob store is listed to be reclaimed now, and the retention
// worker deletes it and its blob once this commits.
func (q AssetQueries) DeleteAsset(ctx context.Context, id AssetID) error {
	if err := q.deleteInlineAsset(ctx, id); err != nil {
		return err
	}
	return q.insertUnlinkedBlobAsset(ctx, id, time.Now())
}

// DeleteUnlinkedAssets deletes the assets with these ids that no resource
// names.
func (q AssetQueries) DeleteUnlinkedAssets(ctx context.Context, ids []AssetID) error {
	if len(ids) == 0 {
		return nil
	}
	values := make(modelg.InValues, len(ids))
	for i, id := range ids {
		values[i] = int64(id)
	}
	return q.deleteUnlinkedAssets(ctx, values)
}
