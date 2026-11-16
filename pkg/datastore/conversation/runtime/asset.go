package runtime

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/optional"
)

// An AssetStore keeps what each asset is in the database. The bytes of an
// asset of at most maxInlineSize bytes are kept in the database too, and
// those of a larger one in a blob store. An asset stored before there was a
// blob store has its bytes in the database whatever its size.
type AssetStore struct {
	db            *tx.DB
	queries       convdb.AssetQueries
	blobs         asset.BlobStore
	maxInlineSize int64
}

var _ asset.AssetStore = (*AssetStore)(nil)

func NewAssetStore(db *tx.DB, blobs asset.BlobStore, maxInlineSize int64) *AssetStore {
	return &AssetStore{
		db:            db,
		queries:       convdb.NewAssetQueries(db),
		blobs:         blobs,
		maxInlineSize: maxInlineSize,
	}
}

func (s *AssetStore) StoreAsset(ctx context.Context, info *asset.AssetInfo) (asset.Asset, error) {
	params := &convdb.AssetCreateParams{
		Size:          info.Size,
		Filename:      info.Filename,
		ExposeToModel: info.ExposeToModel,
		ContentType:   info.ContentType,
	}
	// deleteBlob is set when the bytes go in the blob store.
	var deleteBlob func()
	if info.Size <= s.maxInlineSize {
		data, err := io.ReadAll(io.LimitReader(info.Body, info.Size+1))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) != info.Size {
			return nil, fmt.Errorf("asset body holds %d bytes or more, not %d", len(data), info.Size)
		}
		params.Data = optional.Of(data)
	} else {
		// The blob is put under a random key before the asset is recorded. A
		// blob isn't part of the transaction, so it is deleted if the record
		// fails, or once recorded, if the transaction rolls back.
		key := rand.Text()
		if err := s.blobs.PutBlob(ctx, key, info.Body, info.Size); err != nil {
			return nil, err
		}
		deleteBlob = func() {
			if _, err := s.blobs.DeleteBlobs(context.WithoutCancel(ctx), []string{key}); err != nil {
				log.Error(ctx, "failed to delete the blob of an asset that wasn't stored", "error", err)
			}
		}
		params.BlobKey = optional.Of(key)
	}
	ast, err := s.queries.CreateAsset(ctx, params)
	if err != nil {
		if deleteBlob != nil {
			deleteBlob()
		}
		return nil, err
	}
	if deleteBlob != nil {
		if err := s.db.CallAfterRollback(ctx, deleteBlob); err != nil {
			deleteBlob()
			return nil, err
		}
	}

	return &Asset{
		ai: &convdb.AssetInfo{
			ID:            ast.ID,
			ExposeToModel: ast.ExposeToModel,
			Size:          ast.Size,
			Filename:      ast.Filename,
			ContentType:   ast.ContentType,
			BlobKey:       ast.BlobKey,
		},
		store: s,
	}, nil
}

func (s *AssetStore) GetAsset(ctx context.Context, id string) (asset.Asset, error) {
	assetID, err := common.ParseID[convdb.Asset](id)
	if err != nil {
		return nil, err
	}
	ai, err := s.queries.GetAssetInfo(ctx, assetID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, asset.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return &Asset{ai: ai, store: s}, nil
}

func (s *AssetStore) DeleteAsset(ctx context.Context, id string) error {
	assetID, err := common.ParseID[convdb.Asset](id)
	if err != nil {
		return err
	}
	return s.queries.DeleteAsset(ctx, assetID)
}

type Asset struct {
	ai    *convdb.AssetInfo
	store *AssetStore
}

var _ asset.Asset = (*Asset)(nil)

func (a *Asset) ID() string {
	return a.ai.ID.ExternalRepresentation()
}

func (a *Asset) ExposeToModel() bool {
	return a.ai.ExposeToModel
}

func (a *Asset) Size() int64 {
	return a.ai.Size
}

func (a *Asset) Filename() string {
	return a.ai.Filename
}

func (a *Asset) ContentType() string {
	return a.ai.ContentType
}

func (a *Asset) Open(ctx context.Context) (io.ReadCloser, error) {
	if a.ai.BlobKey.HasValue() {
		return a.store.blobs.OpenBlob(ctx, a.ai.BlobKey.Value())
	}
	data, err := a.store.queries.GetAssetData(ctx, a.ai.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, asset.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	return io.NopCloser(bytes.NewReader(data)), nil
}

// missingAsset stands in for an asset that was deleted. It keeps the name and
// media type its resource was stored with.
type missingAsset struct {
	name        string
	contentType string
}

var _ asset.Asset = (*missingAsset)(nil)

func (m *missingAsset) ID() string          { return "" }
func (m *missingAsset) Size() int64         { return 0 }
func (m *missingAsset) Filename() string    { return m.name }
func (m *missingAsset) ContentType() string { return m.contentType }
func (m *missingAsset) ExposeToModel() bool { return false }

func (m *missingAsset) Open(context.Context) (io.ReadCloser, error) {
	return nil, asset.ErrNotFound
}
