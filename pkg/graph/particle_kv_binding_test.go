package graph

import (
	"context"
	"testing"

	"github.com/partite-ai/optional"
	prt "github.com/partite-ai/particles/runtime"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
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
