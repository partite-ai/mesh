package workspace

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/filestore"
)

// Registry hands out Workspace values constructed against the injected
// process-wide filestore.Backend and WorkspaceKVQueries. Callers ask for
// rows by id (the runtime path) or by name (config / management paths)
// and get back a Workspace ready to serve KV/FS access.
type Registry struct {
	q         configuration.WorkspaceQueries
	kvq       conversation.WorkspaceKVQueries
	fsBackend filestore.Backend
}

// NewRegistry constructs the Registry. fsBackend may be nil for builds
// that don't enable the filestore; in that case FS() on any loaded
// Workspace returns an error. KV remains fully functional.
func NewRegistry(q configuration.WorkspaceQueries, kvq conversation.WorkspaceKVQueries, fsBackend filestore.Backend) *Registry {
	return &Registry{q: q, kvq: kvq, fsBackend: fsBackend}
}

// Load returns the Workspace with id, hydrated with the registry's
// injected dependencies. Returns an error if the row is missing.
func (r *Registry) Load(ctx context.Context, id configuration.WorkspaceID) (*Workspace, error) {
	row, err := r.q.GetWorkspace(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("workspace: load %v: %w", id, err)
	}
	if row == nil {
		return nil, fmt.Errorf("workspace: id %v not found", id)
	}
	return r.wrap(row), nil
}

// LoadByName resolves a workspace by its (unique) name. Used by the
// GraphQL CRUD path where the user identifies workspace by name.
func (r *Registry) LoadByName(ctx context.Context, name string) (*Workspace, error) {
	if name == "" {
		return nil, errors.New("workspace: name is required")
	}
	row, err := r.q.GetWorkspaceByName(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("workspace: load %q: %w", name, err)
	}
	if row == nil {
		return nil, fmt.Errorf("workspace: %q not found", name)
	}
	return r.wrap(row), nil
}

// LoadMany returns a map of id → Workspace for the requested ids.
// Missing ids are absent from the map; the caller decides how to treat
// them (a partial map is normal during transient races between binding
// reads and a workspace delete).
//
// The implementation issues one GetWorkspace per unique id rather than
// a single IN-list query — the modelg-generated query doesn't expand
// slice placeholders, and N for any one dispatch is bounded by the
// number of mounts (typically <5) plus the kv binding.
func (r *Registry) LoadMany(ctx context.Context, ids []configuration.WorkspaceID) (map[configuration.WorkspaceID]*Workspace, error) {
	if len(ids) == 0 {
		return map[configuration.WorkspaceID]*Workspace{}, nil
	}
	out := make(map[configuration.WorkspaceID]*Workspace, len(ids))
	for _, id := range ids {
		if _, ok := out[id]; ok {
			continue
		}
		row, err := r.q.GetWorkspace(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("workspace: load %v: %w", id, err)
		}
		if row == nil {
			continue
		}
		out[id] = r.wrap(row)
	}
	return out, nil
}

func (r *Registry) wrap(row *configuration.Workspace) *Workspace {
	return &Workspace{
		Workspace:  *row,
		storageKey: strconv.FormatInt(int64(row.ID), 10),
		fsBackend:  r.fsBackend,
		kvq:        r.kvq,
	}
}
