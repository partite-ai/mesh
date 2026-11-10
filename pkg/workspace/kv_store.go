package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/optional"
	kvpkg "github.com/partite-ai/particles/kv"
)

// workspaceKVStore implements particles/kv.Store against the
// conversation DB's workspace_kv table. It is the only KV implementation
// used by the workspaces package; there is no factory or backend
// indirection on the KV side.
type workspaceKVStore struct {
	q         conversation.WorkspaceKVQueries
	namespace string
	// workspaceID and conversationID are the parts of the namespace, which
	// each row repeats.
	workspaceID    string
	conversationID optional.Optional[string]
}

var _ kvpkg.Store = (*workspaceKVStore)(nil)

func (s *workspaceKVStore) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := s.q.Get(ctx, s.namespace, key)
	if err != nil {
		// modelg returns sql.ErrNoRows for a missing key; that's a
		// (not-present, no error) result from the kv.Store contract.
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("get: %w", err)
	}
	if v == nil {
		return "", false, nil
	}
	return string(v), true, nil
}

func (s *workspaceKVStore) Set(ctx context.Context, key, value string) error {
	if err := s.q.Upsert(ctx, s.namespace, key, value, s.workspaceID, s.conversationID); err != nil {
		return fmt.Errorf("set: %w", err)
	}
	return nil
}

func (s *workspaceKVStore) Delete(ctx context.Context, key string) error {
	return s.q.Delete(ctx, s.namespace, key)
}

func (s *workspaceKVStore) List(ctx context.Context, prefix string) ([]string, error) {
	keys, err := s.q.ListWithPrefix(ctx, s.namespace, prefix)
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	return keys, nil
}
