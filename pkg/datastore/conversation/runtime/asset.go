package runtime

import (
	"context"
	"database/sql"
	"errors"
	"io"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// An AssetStore keeps what each asset is in the database, and its content in
// a blob the asset owns.
type AssetStore struct {
	queries convdb.AssetQueries
	blobs   *blob.Store[convdb.BlobID]
}

var _ asset.AssetStore = (*AssetStore)(nil)

// NewAssetStore keeps the content of an asset of at most maxInlineSize bytes
// in the database, and that of a larger one in backend.
func NewAssetStore(db *tx.DB, backend blob.Backend, maxInlineSize int64) *AssetStore {
	return &AssetStore{
		queries: convdb.NewAssetQueries(db),
		blobs:   blob.NewStore(db, convdb.NewBlobQueries(db), backend, maxInlineSize),
	}
}

func (s *AssetStore) StoreAsset(ctx context.Context, info *asset.AssetInfo) (asset.Asset, error) {
	blobID, err := s.blobs.Put(ctx, info.Body, info.Size)
	if err != nil {
		return nil, err
	}
	ast, err := s.queries.CreateAsset(ctx, &convdb.AssetCreateParams{
		ExposeToModel: info.ExposeToModel,
		Filename:      info.Filename,
		ContentType:   info.ContentType,
		BlobID:        blobID,
	})
	if err != nil {
		return nil, err
	}
	return &Asset{
		ai: &convdb.AssetInfo{
			ID:            ast.ID,
			ExposeToModel: ast.ExposeToModel,
			Filename:      ast.Filename,
			ContentType:   ast.ContentType,
			BlobID:        blobID,
			Size:          info.Size,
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
	content, err := a.store.blobs.Open(ctx, a.ai.BlobID)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, asset.ErrNotFound
	}
	return content, err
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
