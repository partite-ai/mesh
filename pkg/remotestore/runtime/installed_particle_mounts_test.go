package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// TestRemoteInstalledParticleMountsResolver resolves an install with a kv
// binding and one mount. Each workspace comes back with the name and scope
// the cloud sent, from the one request.
func TestRemoteInstalledParticleMountsResolver(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/installed_particles/ipt_one/mounts" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(remotestore.InstalledParticleMountsInfo{
			KvWorkspace: &remotestore.WorkspaceInfo{ID: "wsp_kv", Name: "state", Scope: int(configuration.WorkspaceScopeGlobal)},
			Mounts: []remotestore.InstalledParticleMountInfo{{
				MountName: "notes",
				Workspace: remotestore.WorkspaceInfo{ID: "wsp_notes", Name: "notes", Scope: int(configuration.WorkspaceScopeConversation)},
			}},
		})
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)

	resolver := NewRemoteInstalledParticleMountsResolver(base, "prt_ak_KEY_secret", nil, nil, conversation.WorkspaceKVQueries{})
	ipm, err := resolver.Resolve(t.Context(), "ipt_one")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if requests != 1 {
		t.Fatalf("made %d requests, want 1", requests)
	}
	if ipm.KVWorkspace == nil || ipm.KVWorkspace.Name != "state" || ipm.KVWorkspace.Scope != configuration.WorkspaceScopeGlobal {
		t.Fatalf("kv workspace = %+v", ipm.KVWorkspace)
	}
	if len(ipm.Mounts) != 1 || ipm.Mounts[0].MountName != "notes" || ipm.Mounts[0].Workspace.Scope != configuration.WorkspaceScopeConversation {
		t.Fatalf("mounts = %+v", ipm.Mounts)
	}
}
