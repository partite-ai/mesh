// Package assettest holds an asset for tests, held in memory.
package assettest

import (
	"bytes"
	"context"
	"io"
	"sync"

	"github.com/partite-ai/mesh/pkg/asset"
)

// An Asset holds its bytes in memory. It counts how often it is opened.
type Asset struct {
	AssetID     string
	Name        string
	MediaType   string
	Data        []byte
	Deleted     bool
	mu          sync.Mutex
	openedTimes int
}

var _ asset.Asset = (*Asset)(nil)

// New returns an asset that holds data.
func New(id string, mediaType string, data []byte) *Asset {
	return &Asset{AssetID: id, MediaType: mediaType, Data: data}
}

func (a *Asset) ID() string          { return a.AssetID }
func (a *Asset) Size() int64         { return int64(len(a.Data)) }
func (a *Asset) Filename() string    { return a.Name }
func (a *Asset) ContentType() string { return a.MediaType }
func (a *Asset) ExposeToModel() bool { return true }

// Open opens the bytes, or fails with asset.ErrNotFound for a deleted asset.
func (a *Asset) Open(context.Context) (io.ReadCloser, error) {
	a.mu.Lock()
	a.openedTimes++
	a.mu.Unlock()
	if a.Deleted {
		return nil, asset.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(a.Data)), nil
}

// Opened is how often the asset was opened.
func (a *Asset) Opened() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.openedTimes
}
