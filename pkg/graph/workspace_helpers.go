package graph

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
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

// normalizeWorkspaceName normalizes the name of a file or folder in a folder.
// It must be one path element: "." would name the folder itself.
func normalizeWorkspaceName(name string) (string, error) {
	name, err := normalizeWorkspacePath(name)
	if err != nil {
		return "", err
	}
	if path.Base(name) != name || name == "." {
		return "", fmt.Errorf("invalid file name")
	}
	return name, nil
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

	// The data of a conversation-scoped workspace is removed with its
	// conversation, so a conversation that isn't there would leave behind
	// what was written for it, and the folders even a read makes.
	if wsp.Scope == configuration.WorkspaceScopeConversation {
		notFound := fmt.Errorf("there is no conversation %q", ac.ConversationID)
		convID, err := common.ParseID[conversation.Conversation](ac.ConversationID)
		if err != nil {
			return nil, workspace.AccessContext{}, notFound
		}
		_, err = r.conversationQueries.GetConversation(ctx, convID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, workspace.AccessContext{}, notFound
		}
		if err != nil {
			log.Error(ctx, "failed to get the conversation of a workspace", "error", err)
			return nil, workspace.AccessContext{}, err
		}
	}

	return wsp, ac, nil
}

// loadWorkspaceInOwnTransaction is loadWorkspace in a read-only transaction
// of its own.
func (r *Resolver) loadWorkspaceInOwnTransaction(ctx context.Context, id common.EntityID[configuration.Workspace], conversationID *string) (*workspace.Workspace, workspace.AccessContext, error) {
	type loaded struct {
		workspace *workspace.Workspace
		access    workspace.AccessContext
	}
	got, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (loaded, error) {
		wsp, ac, err := r.loadWorkspace(ctx, id, conversationID)
		return loaded{workspace: wsp, access: ac}, err
	})
	return got.workspace, got.access, err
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
// implied by conversationID. It reads the workspace in a transaction of its
// own, and its caller uses the files with none open, then closes it.
func (r *Resolver) workspaceFS(ctx context.Context, id common.EntityID[configuration.Workspace], conversationID *string) (filestore.FS, error) {
	wsp, ac, err := r.loadWorkspaceInOwnTransaction(ctx, id, conversationID)
	if err != nil {
		return nil, err
	}

	return log.Check(wsp.FS(ctx, ac)).LogError(ctx, "failed to get workspace filesystem")
}
