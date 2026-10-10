package runtime

import (
	"context"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/workspace"
)

// RemoteInstalledParticleMountsResolver is the cloud-mode implementation
// of particle.InstalledParticleMountsResolver. It fetches the wiring
// for an installed particle from the cloud control plane via a single
// HTTP GET keyed by the install id. The response carries each
// workspace's configuration; the workspaces' data stays on this mesh:
// KV in the local database, files in the local filestore.
type RemoteInstalledParticleMountsResolver struct {
	rsc       *remoteStoreClient
	fsBackend filestore.Backend
	kvq       conversation.WorkspaceKVQueries
}

// NewRemoteInstalledParticleMountsResolver constructs the resolver.
// fsBackend may be nil for builds that don't enable the filestore, as
// with workspace.NewRegistry.
func NewRemoteInstalledParticleMountsResolver(serverURL *url.URL, apiKeyID, apiKeySecret string, fsBackend filestore.Backend, kvq conversation.WorkspaceKVQueries) *RemoteInstalledParticleMountsResolver {
	return &RemoteInstalledParticleMountsResolver{
		rsc:       &remoteStoreClient{baseURL: serverURL, apiKeyID: apiKeyID, apiKeySecret: apiKeySecret},
		fsBackend: fsBackend,
		kvq:       kvq,
	}
}

// Resolve implements particle.InstalledParticleMountsResolver.
func (r *RemoteInstalledParticleMountsResolver) Resolve(ctx context.Context, installedID particle.ID) (*particle.InstalledParticleMounts, error) {
	var info remotestore.InstalledParticleMountsInfo
	if err := r.rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/installed_particles/%s/mounts", url.PathEscape(string(installedID))),
		Target: &info,
	}); err != nil {
		return nil, fmt.Errorf("fetch installed particle mounts: %w", err)
	}
	out := &particle.InstalledParticleMounts{
		Mounts: make([]particle.Mount, 0, len(info.Mounts)),
	}
	if info.KvWorkspace != nil {
		out.KVWorkspace = r.cloudWorkspace(info.KvWorkspace)
	}
	for _, m := range info.Mounts {
		out.Mounts = append(out.Mounts, particle.Mount{
			MountName: m.MountName,
			Workspace: r.cloudWorkspace(&m.Workspace),
		})
	}
	return out, nil
}

// cloudWorkspace builds a workspace from the cloud's configuration. Its id
// passes through as the cloud encoded it: the cloud encrypts ids with its
// own key.
func (r *RemoteInstalledParticleMountsResolver) cloudWorkspace(info *remotestore.WorkspaceInfo) *workspace.Workspace {
	return workspace.NewCloudWorkspace(workspace.EncodedWorkspaceID(info.ID), info.Name, configuration.WorkspaceScope(info.Scope), r.fsBackend, r.kvq)
}
