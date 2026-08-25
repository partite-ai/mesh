package graph

import (
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/workspace"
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
			return workspace.AccessContext{}, fmt.Errorf("conversation id must not be supplied when uploading to a globally scoped workspace")
		}
	case configuration.WorkspaceScopeConversation:
		if conversationID == nil {
			return workspace.AccessContext{}, fmt.Errorf("conversation id must be supplied when uploading to a conversation scoped workspace")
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
