package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/modelg"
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

// ErrKVQuota is returned for a value larger than a workspace takes, or for a
// key the database refuses by another check on workspace values, such as a
// limit on keys. A value is at most 64 KiB: KV is for small values, and files
// are for anything larger. It is a kv.ErrQuotaExceeded, so a particle is told
// its write went past a quota.
var ErrKVQuota = fmt.Errorf("workspace: %w", kvpkg.ErrQuotaExceeded)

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
	err := s.q.Upsert(ctx, s.namespace, key, value, s.workspaceID, s.conversationID)
	if err == nil {
		return nil
	}
	if checkErr, ok := errors.AsType[*modelg.CheckConstraintError](err); ok {
		if checkErr.ConstraintName == "workspace_kv_value_too_large" {
			return perrors.WithMessage(ErrKVQuota, fmt.Sprintf(
				"The value of %q is %d bytes, and a workspace value can be at most 65,536. Store larger data in the workspace's files.",
				key, len(value)))
		}
		return perrors.WithMessage(ErrKVQuota, fmt.Sprintf(
			"Setting %q would go past a limit on workspace values (%s). Delete some keys first.",
			key, checkErr.ConstraintName))
	}
	return fmt.Errorf("set: %w", err)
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
