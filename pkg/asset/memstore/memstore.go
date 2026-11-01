// Package memstore holds assets in memory, for a mesh that keeps nothing once
// it stops.
package memstore

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"sync"

	"github.com/partite-ai/mesh/pkg/asset"
)

// A Store holds assets in memory, with ids in the order they were stored.
type Store struct {
	mu     sync.Mutex
	assets map[string]*storedAsset
	next   int
}

var _ asset.AssetStore = (*Store)(nil)

func New() *Store {
	return &Store{assets: map[string]*storedAsset{}}
}

func (s *Store) StoreAsset(_ context.Context, info *asset.AssetInfo) (asset.Asset, error) {
	data, err := io.ReadAll(info.Body)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	stored := &storedAsset{store: s, id: "a" + strconv.Itoa(s.next), info: *info, data: data}
	stored.info.Body = nil
	s.assets[stored.id] = stored
	return stored, nil
}

func (s *Store) GetAsset(_ context.Context, id string) (asset.Asset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.assets[id]
	if !ok {
		return nil, asset.ErrNotFound
	}
	return stored, nil
}

func (s *Store) DeleteAsset(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.assets, id)
	return nil
}

// Len is how many assets the store holds.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.assets)
}

type storedAsset struct {
	store *Store
	id    string
	info  asset.AssetInfo
	data  []byte
}

func (a *storedAsset) ID() string          { return a.id }
func (a *storedAsset) Size() int64         { return int64(len(a.data)) }
func (a *storedAsset) Filename() string    { return a.info.Filename }
func (a *storedAsset) ContentType() string { return a.info.ContentType }
func (a *storedAsset) ExposeToModel() bool { return a.info.ExposeToModel }

// Open opens the bytes, or fails with asset.ErrNotFound once the asset is
// deleted.
func (a *storedAsset) Open(context.Context) (io.ReadCloser, error) {
	a.store.mu.Lock()
	_, ok := a.store.assets[a.id]
	a.store.mu.Unlock()
	if !ok {
		return nil, asset.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(a.data)), nil
}
