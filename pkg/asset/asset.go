package asset

import (
	"context"
	"errors"
	"io"
)

// ErrNotFound is returned for an asset that does not exist.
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
}

type AssetInfo struct {
	ExposeToModel bool
	Filename      string
	ContentType   string
	Size          int64
	Body          io.Reader
}

// A BlobStore keeps the bytes of assets, each under a key the asset store
// chose. The asset store keeps what the bytes are.
type BlobStore interface {
	// PutBlob stores size bytes read from body under key. It fails if body
	// holds more or fewer than size bytes.
	PutBlob(ctx context.Context, key string, body io.Reader, size int64) error
	// OpenBlob returns ErrNotFound for a key with nothing stored under it.
	OpenBlob(ctx context.Context, key string) (io.ReadCloser, error)
	// DeleteBlobs deletes what is stored under each of keys. A key with
	// nothing stored under it is skipped. It returns the keys it could not
	// delete, with an error saying why.
	DeleteBlobs(ctx context.Context, keys []string) ([]string, error)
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
