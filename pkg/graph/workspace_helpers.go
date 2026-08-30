package graph

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/workspace"
	kvpkg "github.com/partite-ai/particles/kv"
)

// workspaceScopeFromModel translates the GraphQL enum to the storage
// integer. Unknown values are rejected so a future enum addition that
// isn't yet wired through doesn't silently become "global".
func workspaceScopeFromModel(s model.WorkspaceScope) (configuration.WorkspaceScope, error) {
	switch s {
	case model.WorkspaceScopeGlobal:
		return configuration.WorkspaceScopeGlobal, nil
	case model.WorkspaceScopeConversation:
		return configuration.WorkspaceScopeConversation, nil
	default:
		return 0, fmt.Errorf("unknown workspace scope %q", s)
	}
}

func workspaceAccessContext(wsp *workspace.Workspace, conversationID *string) (workspace.AccessContext, error) {
	switch wsp.Scope {
	case configuration.WorkspaceScopeGlobal:
		if conversationID != nil {
			return workspace.AccessContext{}, fmt.Errorf("conversation id must not be supplied when using a globally scoped workspace")
		}
	case configuration.WorkspaceScopeConversation:
		if conversationID == nil {
			return workspace.AccessContext{}, fmt.Errorf("conversation id must be supplied when using a conversation scoped workspace")
		}

		return workspace.AccessContext{
			ConversationID: *conversationID,
		}, nil
	}

	return workspace.AccessContext{}, nil
}

func normalizeWorkspacePath(p string) (string, error) {
	if strings.HasPrefix(p, "/") {
		p = "." + p
	}

	p = strings.TrimSuffix(p, "/")
	p = path.Clean(p)
	if !fs.ValidPath(p) {
		return "", fmt.Errorf("invalid path")
	}

	return p, nil
}

// loadWorkspace resolves the workspace along with the access context implied
// by conversationID. Callers that only need the KV store or the filesystem
// should use workspaceKV or workspaceFS instead.
func (r *Resolver) loadWorkspace(ctx context.Context, id common.EntityID[configuration.Workspace], conversationID *string) (*workspace.Workspace, workspace.AccessContext, error) {
	wsp, err := log.Check(r.workspaceRegistry.Load(ctx, id)).LogError(ctx, "failed to get workspace")
	if err != nil {
		return nil, workspace.AccessContext{}, err
	}

	ac, err := workspaceAccessContext(wsp, conversationID)
	if err != nil {
		return nil, workspace.AccessContext{}, err
	}

	return wsp, ac, nil
}

// workspaceKV resolves the workspace's KV store for the access context
// implied by conversationID.
func (r *Resolver) workspaceKV(ctx context.Context, id common.EntityID[configuration.Workspace], conversationID *string) (kvpkg.Store, error) {
	wsp, ac, err := r.loadWorkspace(ctx, id, conversationID)
	if err != nil {
		return nil, err
	}

	return log.Check(wsp.KV(ac)).LogError(ctx, "failed to get workspace key value store")
}

// workspaceFS resolves the workspace's filesystem for the access context
// implied by conversationID.
func (r *Resolver) workspaceFS(ctx context.Context, id common.EntityID[configuration.Workspace], conversationID *string) (fs.FS, error) {
	wsp, ac, err := r.loadWorkspace(ctx, id, conversationID)
	if err != nil {
		return nil, err
	}

	return log.Check(wsp.FS(ctx, ac)).LogError(ctx, "failed to get workspace filesystem")
}
