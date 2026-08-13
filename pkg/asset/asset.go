package asset

import (
	"context"
	"io"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/artifact"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type Asset interface {
	ID() string
	Size() int64
	Filename() string
	ContentType() string
	ExposeToModel() bool
	Open(ctx context.Context) (io.ReadCloser, error)
}

type AssetStore interface {
	StoreAsset(ctx context.Context, asset *AssetInfo) (Asset, error)
	GetAsset(ctx context.Context, id string) (Asset, error)
	DeleteAsset(ctx context.Context, id string) error
}

type AssetInfo struct {
	ExposeToModel bool
	Filename      string
	ContentType   string
	Size          int64
	Body          io.Reader
}

type AssetArtifact struct {
	asset Asset
	md    *AssetArtifactMetdatata
}

var _ artifact.Artifact = (*AssetArtifact)(nil)

type AssetArtifactMetdatata struct {
	PromptInstructions string
}

func NewAssetArtifact(asset Asset, md *AssetArtifactMetdatata) *AssetArtifact {
	if md == nil {
		md = &AssetArtifactMetdatata{}
	}
	return &AssetArtifact{asset: asset, md: md}
}

func (r *AssetArtifact) URL() *url.URL {
	return &url.URL{
		Scheme: "asset",
		Path:   r.asset.ID(),
	}
}
func (r *AssetArtifact) MimeType() string {
	return r.asset.ContentType()
}
func (r *AssetArtifact) PromptInstructions() string {
	return r.md.PromptInstructions
}
func (r *AssetArtifact) Metadata() serializable.VMap {
	return serializable.NewMap(
		serializable.ObjectProperty{
			Key:   "filename",
			Value: serializable.VString(r.asset.Filename()),
		},
	)
}
func (r *AssetArtifact) Operations() []*artifact.Operation {
	return nil
}

func (r *AssetArtifact) HasContent() bool {
	return true
}

func (r *AssetArtifact) ReadContent(ctx context.Context) ([]byte, error) {
	rc, err := r.asset.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	content, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	return content, nil
}
