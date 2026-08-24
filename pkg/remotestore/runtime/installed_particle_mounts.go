package runtime

import (
	"context"
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/optional"
)

// RemoteInstalledParticleMountsResolver is the cloud-mode implementation
// of particle.InstalledParticleMountsResolver. It fetches the wiring
// for an installed particle from the cloud control plane via a single
// HTTP GET keyed by the install id.
type RemoteInstalledParticleMountsResolver struct {
	rsc *remoteStoreClient
}

// NewRemoteInstalledParticleMountsResolver constructs the resolver.
func NewRemoteInstalledParticleMountsResolver(serverURL *url.URL, apiKeyID, apiKeySecret string) *RemoteInstalledParticleMountsResolver {
	return &RemoteInstalledParticleMountsResolver{
		rsc: &remoteStoreClient{baseURL: serverURL, apiKeyID: apiKeyID, apiKeySecret: apiKeySecret},
	}
}

// Resolve implements particle.InstalledParticleMountsResolver. The
// cloud endpoint returns the resolved wiring payload (kv workspace id
// + mount list); this method parses the ids out of the strings the
// wire uses.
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
	if info.KvWorkspaceID != "" {
		kvID, err := common.ParseID[configuration.Workspace](info.KvWorkspaceID)
		if err != nil {
			return nil, fmt.Errorf("parse kv workspace id %q: %w", info.KvWorkspaceID, err)
		}
		out.KVWorkspaceID = optional.Of(kvID)
	}
	for _, m := range info.Mounts {
		mid, err := common.ParseID[configuration.Workspace](m.WorkspaceID)
		if err != nil {
			return nil, fmt.Errorf("parse mount %q workspace id %q: %w", m.MountName, m.WorkspaceID, err)
		}
		out.Mounts = append(out.Mounts, particle.Mount{
			MountName:   m.MountName,
			WorkspaceID: mid,
		})
	}
	return out, nil
}
