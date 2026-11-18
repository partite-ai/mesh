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
	"github.com/partite-ai/optional"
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
	store := &workspaceKVStore{q: d.kvq, namespace: ns, workspaceID: d.storageKey}
	if d.Scope == configuration.WorkspaceScopeConversation {
		store.conversationID = optional.Of(access.ConversationID)
	}
	return store, nil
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
	ns, err := d.FilesNamespace(access)
	if err != nil {
		return nil, err
	}
	return d.fsBackend.Open(ctx, ns)
}

// FilesNamespace is the file store namespace of this workspace's files for
// the access context, for something that opens them on a file store of its
// own, such as a particle running in another process.
func (d *Workspace) FilesNamespace(access AccessContext) (filestore.Namespace, error) {
	if err := d.validateAccess(access); err != nil {
		return nil, err
	}
	// Files are kept by id, not name, so a rename never has to move them.
	if d.Scope == configuration.WorkspaceScopeConversation {
		return append(ConversationFilesNamespace(access.ConversationID), d.storageKey), nil
	}
	return GlobalFilesNamespace(d.storageKey), nil
}

// GlobalFilesNamespace is the file store namespace of a globally scoped
// workspace's files. Deleting the workspace removes it.
func GlobalFilesNamespace(storageKey string) filestore.Namespace {
	return filestore.Namespace{"workspaces", storageKey}
}

// ConversationFilesNamespace is the file store namespace that holds the
// files of every conversation-scoped workspace in one conversation, a
// namespace for each workspace inside it. Deleting the conversation removes
// it; deleting a workspace doesn't, since the conversation may still refer
// to its files.
func ConversationFilesNamespace(conversationID string) filestore.Namespace {
	return filestore.Namespace{"conversations", conversationID}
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

// StorageKey is what a workspace in this database keys its KV rows and
// files by.
func StorageKey(id configuration.WorkspaceID) string {
	return strconv.FormatInt(int64(id), 10)
}
