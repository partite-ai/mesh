package graph

import (
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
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
