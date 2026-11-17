package configuration

import (
	"context"
	"time"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/blob"
)

var (
	_ blob.Records[BlobID] = BlobQueries{}
	_ blob.Queue           = BlobQueries{}
)

func (q BlobQueries) CreateBlob(ctx context.Context, size int64, data optional.Optional[[]byte], key optional.Optional[string]) (BlobID, error) {
	return q.createBlob(ctx, size, data, key)
}

func (q BlobQueries) GetBlob(ctx context.Context, id BlobID) (blob.Record, error) {
	row, err := q.getBlob(ctx, id)
	if err != nil {
		return blob.Record{}, err
	}
	return blob.Record{Size: row.Size, Data: row.Data, Key: row.BlobKey}, nil
}

func (q BlobQueries) FindPendingDeletes(ctx context.Context, retryAfter time.Time, limit int) ([]*blob.PendingDelete, error) {
	rows, err := q.findBlobsPendingDelete(ctx, retryAfter, limit)
	if err != nil {
		return nil, err
	}
	pending := make([]*blob.PendingDelete, len(rows))
	for i, row := range rows {
		pending[i] = &blob.PendingDelete{ID: row.ID, Key: row.BlobKey, Attempts: row.Attempts}
	}
	return pending, nil
}

func (q BlobQueries) DeletePendingDeletes(ctx context.Context, ids []int64) error {
	values := make(modelg.InValues, len(ids))
	for i, id := range ids {
		values[i] = id
	}
	return q.deleteBlobPendingDeletes(ctx, values)
}

func (q BlobQueries) MarkPendingDeletesFailed(ctx context.Context, ids []int64, lastError string) error {
	values := make(modelg.InValues, len(ids))
	for i, id := range ids {
		values[i] = id
	}
	return q.markBlobPendingDeletesFailed(ctx, values, lastError)
}

// BlobContentStoreName is the name the content store of configuration blobs is
// registered under, for transfer URLs.
const BlobContentStoreName = "configuration-blob"
