package runtime

import (
	"bytes"
	"context"
	"io"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/modelg"
)

type AssetStore struct {
	queries convdb.AssetQueries
}

var _ asset.AssetStore = (*AssetStore)(nil)

func NewAssetStore(db modelg.DB) *AssetStore {
	aq := convdb.NewAssetQueries(db)

	return &AssetStore{
		queries: aq,
	}
}

func (s *AssetStore) StoreAsset(ctx context.Context, asset *asset.AssetInfo) (asset.Asset, error) {
	data, err := io.ReadAll(asset.Body)
	if err != nil {
		return nil, err
	}

	ast, err := s.queries.CreateAsset(ctx, &convdb.AssetCreateParams{
		Size:          asset.Size,
		Filename:      asset.Filename,
		ExposeToModel: asset.ExposeToModel,
		ContentType:   asset.ContentType,
		Data:          data,
	})
	if err != nil {
		return nil, err
	}

	return &Asset{
		ai: &convdb.AssetInfo{
			ID:            ast.ID,
			ExposeToModel: ast.ExposeToModel,
			Size:          ast.Size,
			Filename:      ast.Filename,
			ContentType:   ast.ContentType,
		},
		queries: s.queries,
	}, nil
}

func (s *AssetStore) GetAsset(ctx context.Context, id string) (asset.Asset, error) {
	assetID, err := common.ParseID[convdb.Asset](id)
	if err != nil {
		return nil, err
	}
	ai, err := s.queries.GetAssetInfo(ctx, assetID)
	if err != nil {
		return nil, err
	}

	return &Asset{ai: ai, queries: s.queries}, nil
}

func (s *AssetStore) DeleteAsset(ctx context.Context, id string) error {
	assetID, err := common.ParseID[convdb.Asset](id)
	if err != nil {
		return err
	}
	return s.queries.DeleteAsset(ctx, assetID)
}

type Asset struct {
	ai      *convdb.AssetInfo
	queries convdb.AssetQueries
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
	data, err := a.queries.GetAssetData(ctx, a.ai.ID)
	if err != nil {
		return nil, err
	}

	return io.NopCloser(bytes.NewReader(data)), nil
}
