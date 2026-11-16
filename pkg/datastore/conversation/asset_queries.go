package conversation

import (
	"context"
	"time"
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
