package asset

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/resource"
)

// ErrNotFound is returned for an asset that does not exist, or that the
// conversation asking for it has no link to.
var ErrNotFound = errors.New("asset not found")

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

	// DeleteUnlinkedAssets deletes some of the assets stored before
	// storedBefore that no conversation links. It deletes as many as suits
	// one call, and returns how many it deleted and whether there may be more
	// to delete.
	DeleteUnlinkedAssets(ctx context.Context, storedBefore time.Time) (deleted int, more bool, err error)
}

type AssetInfo struct {
	ExposeToModel bool
	Filename      string
	ContentType   string
	Size          int64
	Body          io.Reader
}

// ResourceOf describes an asset as a resource mesh made, such as a file
// attached to a request or an image a tool returned.
func ResourceOf(a Asset) resource.Descriptor {
	return resource.Descriptor{
		Source:   resource.SourceAsset,
		URI:      resource.AssetURI(a.ID()),
		Name:     a.Filename(),
		MimeType: a.ContentType(),
	}
}

// Returned is an asset as a tool returns it: a resource mesh made, with its
// bytes shown.
func Returned(a Asset) *resource.Returned {
	return &resource.Returned{
		Resource: ResourceOf(a),
		Content:  resource.AssetReference(a.ID()),
	}
}

// ReadAll reads an asset's bytes.
func ReadAll(ctx context.Context, a Asset) ([]byte, error) {
	rc, err := a.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}
