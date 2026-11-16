package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"
	prt "github.com/partite-ai/particles/runtime"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// An install read from the database without a KV workspace has the column set
// to nil. A new artifact that grants KV needs a workspace for it.
func TestAnArtifactGrantingKVNeedsAWorkspaceTheInstallLacks(t *testing.T) {
	grantsKV := prt.Manifest{Capabilities: prt.Capabilities{KV: &prt.KVCapability{Enabled: true}}}

	unbound := &configuration.InstalledParticle{KvWorkspaceID: optional.Nil[configuration.WorkspaceID]()}
	if needed, err := particleKVBindingNeeded(context.Background(), nil, unbound, grantsKV); err != nil || !needed {
		t.Errorf("an install with no workspace: needed = %v, %v; want true", needed, err)
	}

	bound := &configuration.InstalledParticle{KvWorkspaceID: optional.Of(configuration.WorkspaceID(5))}
	if needed, err := particleKVBindingNeeded(context.Background(), nil, bound, grantsKV); err != nil || needed {
		t.Errorf("an install with a workspace: needed = %v, %v; want false", needed, err)
	}

	if needed, err := particleKVBindingNeeded(context.Background(), nil, unbound, prt.Manifest{}); err != nil || needed {
		t.Errorf("an artifact without KV: needed = %v, %v; want false", needed, err)
	}
}

// An install of an artifact that grants KV can't be created or updated with
// kvWorkspaceID set to null.
func TestAKVWorkspaceCantBeNull(t *testing.T) {
	r, txDB := configTestResolver(t)
	type created struct {
		artifact *configuration.ParticleArtifact
		install  *configuration.InstalledParticle
	}
	made, err := inTx(t, txDB, func(ctx context.Context) (created, error) {
		ws, err := r.workspaceQueries.CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{Name: "kv", Scope: configuration.WorkspaceScopeGlobal})
		if err != nil {
			return created{}, err
		}
		code, err := r.blobs.PutBytes(ctx, []byte("code"))
		if err != nil {
			return created{}, err
		}
		artifact, err := r.particleArtifactQueries.CreateParticleArtifact(ctx, &configuration.ParticleArtifactCreateParams{
			Name:           "p",
			Version:        "1",
			ManifestJSON:   []byte(`{"name":"p","version":"1","capabilities":{"kv":{"enabled":true}},"tools":[]}`),
			BlobID:         code,
			ArtifactSHA256: "sha",
		})
		if err != nil {
			return created{}, err
		}
		install, err := r.installedParticleQueries.CreateInstalledParticle(ctx, &configuration.InstalledParticleCreateParams{
			Name:                     "p",
			ActiveArtifactID:         artifact.ID,
			AcceptedCapabilitiesJSON: []byte(`{}`),
			KvWorkspaceID:            optional.Of(ws.ID),
		})
		if err != nil {
			return created{}, err
		}
		return created{artifact: artifact, install: install}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	m := &mutationResolver{r}
	null := graphql.OmittableOf[*common.EntityID[configuration.Workspace]](nil)

	if _, err := m.prepareCreateInstalledParticle(ctx, model.CreateInstalledParticleInput{Name: "q", ArtifactID: made.artifact.ID, KvWorkspaceID: null}); err == nil || !strings.Contains(err.Error(), "kvWorkspaceID is required") {
		t.Errorf("creating an install with kvWorkspaceID null: %v; want kvWorkspaceID is required", err)
	}
	if _, err := m.prepareUpdateInstalledParticle(ctx, model.UpdateInstalledParticleInput{InstalledParticleID: made.install.ID, KvWorkspaceID: null}); err == nil || !strings.Contains(err.Error(), "kvWorkspaceID is required") {
		t.Errorf("updating an install with kvWorkspaceID null: %v; want kvWorkspaceID is required", err)
	}
}
