package runtime

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/particle"
	kvpkg "github.com/partite-ai/particles/kv"
)

// ParticleKVBackend is the mesh-side factory that produces a per-particle
// kv.Store. Mesh's KV scope is richer than the upstream interface (global vs.
// conversation, plus the installed particle id, optionally a conversation id);
// the scope is captured here at construction so the returned Store can be
// passed directly to Runtime.NewParticle without any ctx plumbing.
type ParticleKVBackend struct {
	q conversation.ParticleKVQueries
}

func NewParticleKVBackend(q conversation.ParticleKVQueries) *ParticleKVBackend {
	return &ParticleKVBackend{q: q}
}

// Scoped returns a kv.Store namespaced according to scope. Returns an error
// if scope.Namespace() rejects the combination (e.g. conversation scope with
// no conversation id).
func (b *ParticleKVBackend) Scoped(scope particle.KVScope) (kvpkg.Store, error) {
	ns, err := scope.Namespace()
	if err != nil {
		return nil, err
	}
	return &particleKVStore{q: b.q, namespace: ns}, nil
}

type particleKVStore struct {
	q         conversation.ParticleKVQueries
	namespace string
}

var _ kvpkg.Store = (*particleKVStore)(nil)

func (s *particleKVStore) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := s.q.GetParticleKV(ctx, s.namespace, key)
	if err != nil {
		return "", false, fmt.Errorf("get: %w", err)
	}
	if v == nil {
		return "", false, nil
	}
	return string(v), true, nil
}

func (s *particleKVStore) Set(ctx context.Context, key, value string) error {
	if err := s.q.UpsertParticleKV(ctx, s.namespace, key, value); err != nil {
		return fmt.Errorf("set: %w", err)
	}
	return nil
}

func (s *particleKVStore) Delete(ctx context.Context, key string) error {
	return s.q.DeleteParticleKV(ctx, s.namespace, key)
}

func (s *particleKVStore) List(ctx context.Context, prefix string) ([]string, error) {
	keys, err := s.q.ListParticleKVWithPrefix(ctx, s.namespace, prefix)
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	return keys, nil
}
