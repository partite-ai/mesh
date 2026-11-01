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

// ReadAll reads an asset's bytes.
func ReadAll(ctx context.Context, a Asset) ([]byte, error) {
	rc, err := a.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}
