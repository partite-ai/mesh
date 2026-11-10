// Package workspace is the runtime layer for the Workspace configuration
// entity. A Workspace pairs a row-keyed KV (always backed by the configuration
// DB's workspace_kv table) with an fs.FS view (whatever Backend was injected
// at Registry construction — typically a disk-backed filestore). Particles
// reach workspaces via Registry.Load; the executor builds one KV+mount map
// per dispatch.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/filestore"
	kvpkg "github.com/partite-ai/particles/kv"
)

// ErrNoFileStore is returned by FS on a server built without a file store.
var ErrNoFileStore = errors.New("workspace: no file store")

// AccessContext supplies the per-call information needed to resolve a
// conversation-scoped Workspace. ConversationID is required when the
// Workspace's Scope is WorkspaceScopeConversation and rejected
// (returns an error) for globally-scoped workspaces.
type AccessContext struct {
	ConversationID string
}

// Workspace is one configuration.Workspace row hydrated with the
// process-wide hooks it needs to serve KV and FS access: a
// filestore.Backend (injected at Registry construction) and a
// WorkspaceKVQueries (always the database implementation).
//
// Construct via Registry.Load or NewCloudWorkspace — direct construction
// would skip the row lookup that defines name/scope and would require
// manually wiring the injected dependencies.
type Workspace struct {
	configuration.Workspace

	// storageKey is what the KV namespace and the on-disk path are keyed
	// by: the numeric id for a workspace in this database, and the cloud's
	// encoded id for a workspace configured in the cloud.
	storageKey string

	fsBackend filestore.Backend
	kvq       conversation.WorkspaceKVQueries
}

// EncodedWorkspaceID is the encoded form of a workspace id. In cloud
// configuration mode it comes from the cloud, which encrypts ids with its
// own key, so the mesh never decodes it.
type EncodedWorkspaceID string

// NewCloudWorkspace returns a workspace that is configured in the cloud but
// keeps its data on this mesh. Its data is keyed by the cloud's encoded id.
// The embedded row has only Name and Scope set: the mesh cannot decode the
// cloud's id.
func NewCloudWorkspace(id EncodedWorkspaceID, name string, scope configuration.WorkspaceScope, fsBackend filestore.Backend, kvq conversation.WorkspaceKVQueries) *Workspace {
	return &Workspace{
		Workspace:  configuration.Workspace{Name: name, Scope: scope},
		storageKey: string(id),
		fsBackend:  fsBackend,
		kvq:        kvq,
	}
}

// KV returns a kv.Store namespaced for this workspace + access context.
// Errors if the scope rejects the access context.
func (d *Workspace) KV(access AccessContext) (kvpkg.Store, error) {
	ns, err := d.namespace(access)
	if err != nil {
		return nil, err
	}
	return &workspaceKVStore{q: d.kvq, namespace: ns}, nil
}

// FS opens the on-disk root for this workspace + access context via the
// injected filestore.Backend. The caller closes it.
func (d *Workspace) FS(ctx context.Context, access AccessContext) (filestore.FS, error) {
	if err := d.validateAccess(access); err != nil {
		return nil, err
	}
	if d.fsBackend == nil {
		return nil, perrors.WithMessage(ErrNoFileStore, "This server has no file storage, so workspace files are not available.")
	}
	return d.fsBackend.Open(ctx, filestore.Description{
		// The on-disk path is keyed by id, not name, so a rename never
		// has to move files. The filestore's escapePathSegment handles
		// the segment safely.
		Name:           d.storageKey,
		Scope:          d.filestoreScope(),
		ConversationID: access.ConversationID,
	})
}

// namespace returns the KV namespace prefix for this workspace + access.
// Global: "ws-g/{key}". Conversation: "ws-c/{conv}/{key}".
func (d *Workspace) namespace(access AccessContext) (string, error) {
	if err := d.validateAccess(access); err != nil {
		return "", err
	}
	switch d.Scope {
	case configuration.WorkspaceScopeGlobal:
		return "ws-g/" + d.storageKey, nil
	case configuration.WorkspaceScopeConversation:
		return fmt.Sprintf("ws-c/%s/%s", access.ConversationID, d.storageKey), nil
	default:
		return "", fmt.Errorf("workspace: unknown scope %d", d.Scope)
	}
}

func (d *Workspace) validateAccess(access AccessContext) error {
	switch d.Scope {
	case configuration.WorkspaceScopeGlobal:
		// no requirements
	case configuration.WorkspaceScopeConversation:
		if access.ConversationID == "" {
			return errors.New("workspace: conversation scope requires ConversationID")
		}
	default:
		return fmt.Errorf("workspace: unknown scope %d", d.Scope)
	}
	return nil
}

func (d *Workspace) filestoreScope() filestore.Scope {
	switch d.Scope {
	case configuration.WorkspaceScopeGlobal:
		return filestore.ScopeGlobal
	case configuration.WorkspaceScopeConversation:
		return filestore.ScopeConversation
	default:
		// Caller already passed through validateAccess; an unknown
		// scope can't reach here.
		return 0
	}
}

// PendingDeleteTargets returns the LIKE pattern matching the KV namespaces
// and the fs description the cleanup worker purges for a deleted workspace.
// The returned values are independent of the live row — they're keyed by
// id+scope, which the worker snapshots into workspace_pending_delete at
// deletion time.
func PendingDeleteTargets(id configuration.WorkspaceID, scope configuration.WorkspaceScope) (kvNamespacePattern string, fsDescription filestore.Description, err error) {
	switch scope {
	case configuration.WorkspaceScopeGlobal:
		return fmt.Sprintf("ws-g/%d", id),
			filestore.Description{
				Name:  strconv.FormatInt(int64(id), 10),
				Scope: filestore.ScopeGlobal,
			}, nil
	case configuration.WorkspaceScopeConversation:
		// Conversation-scoped namespaces are "ws-c/{conv}/{id}", so the
		// pattern matches every conversation's namespace for this id, and
		// the fs side iterates conversations/*/{id}.
		return fmt.Sprintf("ws-c/%%/%d", id),
			filestore.Description{
				Name:  strconv.FormatInt(int64(id), 10),
				Scope: filestore.ScopeConversation,
			}, nil
	default:
		return "", filestore.Description{}, fmt.Errorf("workspace: unknown scope %d", scope)
	}
}

// ConversationKVPattern returns the LIKE pattern matching the KV namespaces of
// every conversation-scoped workspace of one conversation.
func ConversationKVPattern(conversationID string) string {
	return "ws-c/" + conversationID + "/%"
}
