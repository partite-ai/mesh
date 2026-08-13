package particle_test

import (
	"context"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// TestParticleAgentAssociation_CopyTrigger exercises the
// insert_agent_version_copy_particle_associations trigger added in migration
// 20260515000001. The behaviour mirrors the MCP-connection trigger: when a
// new is_latest=1 agent_version row is inserted, every particle association
// from the previous (now-archived) latest version is duplicated onto the new
// version, preserving tool_filter and kv_scope so an UpdateAgent that
// doesn't touch particles still has them attached on the new version.
func TestParticleAgentAssociation_CopyTrigger(t *testing.T) {
	ctx := context.Background()
	txDB := setupInMemoryDB(t)

	agentQueries := configuration.NewAgentQueries(txDB)
	agentVersionQueries := configuration.NewAgentVersionQueries(txDB)
	artifactQueries := configuration.NewParticleArtifactQueries(txDB)
	installQueries := configuration.NewInstalledParticleQueries(txDB)
	assocQueries := configuration.NewParticleAgentAssociationQueries(txDB)

	type fixture struct {
		v1ID                  configuration.AgentVersionID
		v2ID                  configuration.AgentVersionID
		install1ID, install2ID configuration.InstalledParticleID
	}

	fx, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (fixture, error) {
		var out fixture

		agent, err := agentQueries.CreateAgent(ctx, &configuration.AgentCreateParams{Name: "trigger-test-agent"})
		if err != nil {
			return out, err
		}
		v1, err := agentVersionQueries.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
			AgentID:          agent.ID,
			TaskInstructions: optional.Of("v1 instructions"),
			ModelComplexity:  optional.Of(model.ComplexityLow),
			InputMessageType: optional.Of(&serializable.TMap{}),
		})
		if err != nil {
			return out, err
		}
		out.v1ID = v1.ID

		// Two installed particles so we cover the copy of *all* rows, not just
		// the first.
		artifact, err := artifactQueries.CreateParticleArtifact(ctx, &configuration.ParticleArtifactCreateParams{
			Name:          "hello-art",
			Version:       "0.0.1",
			ManifestJSON:  []byte(`{"name":"hello"}`),
			ArtifactBytes: []byte("not-a-real-tarball"),
		})
		if err != nil {
			return out, err
		}
		install1, err := installQueries.CreateInstalledParticle(ctx, &configuration.InstalledParticleCreateParams{
			Name:                     "install-A",
			ActiveArtifactID:         artifact.ID,
			AcceptedCapabilitiesJSON: []byte(`{}`),
		})
		if err != nil {
			return out, err
		}
		out.install1ID = install1.ID
		install2, err := installQueries.CreateInstalledParticle(ctx, &configuration.InstalledParticleCreateParams{
			Name:                     "install-B",
			ActiveArtifactID:         artifact.ID,
			AcceptedCapabilitiesJSON: []byte(`{}`),
		})
		if err != nil {
			return out, err
		}
		out.install2ID = install2.ID

		// Associate both on v1, with distinct tool filter and kv scope so we
		// can verify those fields are copied (not just the IDs).
		if _, err := assocQueries.CreateParticleAgentAssociation(ctx, &configuration.ParticleAgentAssociationCreateParams{
			AgentVersionID:      v1.ID,
			InstalledParticleID: install1.ID,
			ToolFilter: &configuration.InstalledParticleToolFilterSpec{
				FilterType: configuration.InstalledParticleToolFilterTypeList,
				ToolList:   []string{"greet"},
			},
			KVScope: configuration.ParticleKVScopeConversation,
		}); err != nil {
			return out, err
		}
		if _, err := assocQueries.CreateParticleAgentAssociation(ctx, &configuration.ParticleAgentAssociationCreateParams{
			AgentVersionID:      v1.ID,
			InstalledParticleID: install2.ID,
			ToolFilter:          nil, // FilterType=NONE via NULL row, must remain NULL on copy
			KVScope:             configuration.ParticleKVScopeGlobal,
		}); err != nil {
			return out, err
		}

		// Bumping the version is what fires the trigger.
		v2, err := agentVersionQueries.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
			AgentID:          agent.ID,
			TaskInstructions: optional.Of("v2 instructions"),
		})
		if err != nil {
			return out, err
		}
		out.v2ID = v2.ID

		return out, nil
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if fx.v2ID == fx.v1ID {
		t.Fatalf("v2 id %d should differ from v1 id %d", fx.v2ID, fx.v1ID)
	}

	v1Assocs, err := readAssocs(ctx, txDB, assocQueries, fx.v1ID)
	if err != nil {
		t.Fatalf("read v1: %v", err)
	}
	v2Assocs, err := readAssocs(ctx, txDB, assocQueries, fx.v2ID)
	if err != nil {
		t.Fatalf("read v2: %v", err)
	}

	if len(v1Assocs) != 2 {
		t.Fatalf("v1 should still have its 2 associations, got %d", len(v1Assocs))
	}
	if len(v2Assocs) != 2 {
		t.Fatalf("trigger should have copied 2 associations to v2, got %d", len(v2Assocs))
	}

	byInstall := make(map[configuration.InstalledParticleID]*configuration.ParticleAgentAssociation, 2)
	for _, a := range v2Assocs {
		byInstall[a.InstalledParticleID] = a
	}

	a1 := byInstall[fx.install1ID]
	if a1 == nil {
		t.Fatalf("install-A association not copied to v2")
	}
	if a1.ToolFilter == nil ||
		a1.ToolFilter.FilterType != configuration.InstalledParticleToolFilterTypeList ||
		len(a1.ToolFilter.ToolList) != 1 || a1.ToolFilter.ToolList[0] != "greet" {
		t.Errorf("install-A tool filter not preserved: %+v", a1.ToolFilter)
	}
	if a1.KVScope != configuration.ParticleKVScopeConversation {
		t.Errorf("install-A kv scope not preserved: got %v want Conversation", a1.KVScope)
	}

	a2 := byInstall[fx.install2ID]
	if a2 == nil {
		t.Fatalf("install-B association not copied to v2")
	}
	if a2.ToolFilter != nil {
		t.Errorf("install-B should have nil ToolFilter (NULL row), got %+v", a2.ToolFilter)
	}
	if a2.KVScope != configuration.ParticleKVScopeGlobal {
		t.Errorf("install-B kv scope not preserved: got %v want Global", a2.KVScope)
	}

	// The copied rows have to be distinct from the originals — same data,
	// different primary keys — so future edits on v2 don't bleed back to v1.
	v1IDs := map[configuration.ParticleAgentAssociationID]struct{}{}
	for _, a := range v1Assocs {
		v1IDs[a.ID] = struct{}{}
	}
	for _, a := range v2Assocs {
		if _, collides := v1IDs[a.ID]; collides {
			t.Errorf("v2 association id %d collides with a v1 association id", a.ID)
		}
	}
}

// TestDeleteInstalledParticle_RESTRICT verifies migration
// 20260515000002 — once an InstalledParticle is associated with an agent
// version, deleting it must error rather than silently cascading the
// association away (the previous CASCADE behaviour). Mirrors MCP's
// ON DELETE RESTRICT semantics.
func TestDeleteInstalledParticle_RESTRICT(t *testing.T) {
	ctx := context.Background()
	txDB := setupInMemoryDB(t)

	agentQueries := configuration.NewAgentQueries(txDB)
	agentVersionQueries := configuration.NewAgentVersionQueries(txDB)
	artifactQueries := configuration.NewParticleArtifactQueries(txDB)
	installQueries := configuration.NewInstalledParticleQueries(txDB)
	assocQueries := configuration.NewParticleAgentAssociationQueries(txDB)

	var installID configuration.InstalledParticleID

	if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		agent, err := agentQueries.CreateAgent(ctx, &configuration.AgentCreateParams{Name: "restrict-test"})
		if err != nil {
			return struct{}{}, err
		}
		v1, err := agentVersionQueries.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
			AgentID:          agent.ID,
			TaskInstructions: optional.Of("instructions"),
			ModelComplexity:  optional.Of(model.ComplexityLow),
			InputMessageType: optional.Of(&serializable.TMap{}),
		})
		if err != nil {
			return struct{}{}, err
		}
		artifact, err := artifactQueries.CreateParticleArtifact(ctx, &configuration.ParticleArtifactCreateParams{
			Name:          "hello-art",
			Version:       "0.0.1",
			ManifestJSON:  []byte(`{"name":"hello"}`),
			ArtifactBytes: []byte("not-a-real-tarball"),
		})
		if err != nil {
			return struct{}{}, err
		}
		install, err := installQueries.CreateInstalledParticle(ctx, &configuration.InstalledParticleCreateParams{
			Name:                     "wired-up",
			ActiveArtifactID:         artifact.ID,
			AcceptedCapabilitiesJSON: []byte(`{}`),
		})
		if err != nil {
			return struct{}{}, err
		}
		installID = install.ID
		_, err = assocQueries.CreateParticleAgentAssociation(ctx, &configuration.ParticleAgentAssociationCreateParams{
			AgentVersionID:      v1.ID,
			InstalledParticleID: install.ID,
			KVScope:             configuration.ParticleKVScopeGlobal,
		})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Now try to delete the InstalledParticle. With RESTRICT, this should
	// error; with CASCADE, it would silently succeed and remove the
	// association.
	_, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, installQueries.DeleteInstalledParticle(ctx, installID)
	})
	if err == nil {
		t.Fatal("expected DeleteInstalledParticle to fail while association exists; FK is still CASCADE")
	}
	if !strings.Contains(err.Error(), "FOREIGN KEY") && !strings.Contains(err.Error(), "constraint") {
		t.Errorf("expected a FK/constraint error, got: %v", err)
	}
}

func readAssocs(ctx context.Context, txDB *tx.DB, q configuration.ParticleAgentAssociationQueries, vID configuration.AgentVersionID) ([]*configuration.ParticleAgentAssociation, error) {
	var out []*configuration.ParticleAgentAssociation
	_, err := tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (struct{}, error) {
		rows, err := q.FindParticleAgentAssociationsForAgentVersion(ctx, vID)
		if err != nil {
			return struct{}{}, err
		}
		out = rows
		return struct{}{}, nil
	})
	return out, err
}
