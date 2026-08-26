package download

import (
	"context"
	"io/fs"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	fsdownload "github.com/partite-ai/mesh/pkg/filestore/download"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/workspace"
)

// Resolver is the workspace's side of the download handler: it looks a
// token up in the grant store and opens the workspace file the grant
// names.
type Resolver struct {
	grants   GrantStore
	registry *workspace.Registry
	db       *tx.DB
}

var _ fsdownload.GrantStore = (*Resolver)(nil)

// NewResolver builds the Resolver. db backs the workspace-row lookup
// that opening a grant's file needs.
func NewResolver(grants GrantStore, registry *workspace.Registry, db *tx.DB) *Resolver {
	return &Resolver{grants: grants, registry: registry, db: db}
}

// Redeem implements filestore/download.GrantStore. A grant is the whole
// authorization — nothing about the caller is re-checked, since the
// process redeeming a link holds no credentials of its own.
func (r *Resolver) Redeem(ctx context.Context, token string) (fs.File, bool) {
	grant, ok := r.grants.Lookup(ctx, token)
	if !ok {
		return nil, false
	}

	// The row lookup needs a transaction; streaming does not, and
	// holding a pool connection for the length of a transfer would be a
	// good way to exhaust the pool. So the transaction covers opening
	// the file and nothing more — the fs.File outlives it.
	f, err := tx.DoTx(ctx, r.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (fs.File, error) {
		wsp, err := r.registry.Load(ctx, grant.WorkspaceID)
		if err != nil {
			return nil, err
		}

		wsFS, err := wsp.FS(ctx, workspace.AccessContext{ConversationID: grant.ConversationID})
		if err != nil {
			return nil, err
		}

		return wsFS.Open(grant.Path)
	})
	if err != nil {
		log.Error(ctx, "workspace file download: failed to open file", "workspaceID", grant.WorkspaceID, "error", err)
		return nil, false
	}

	return f, true
}
