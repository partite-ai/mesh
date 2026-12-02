package configuration_test

import (
	"context"
	"errors"
	"testing"

	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// versionsTest is a mesh with an agent, in a database of its own.
type versionsTest struct {
	t          *testing.T
	txDB       *tx.DB
	meshID     configuration.MeshID
	modelSetID configuration.ModelSetID
	agentID    configuration.AgentID
	meshes     configuration.MeshQueries
	versions   configuration.MeshVersionQueries
	agents     configuration.AgentQueries
	agentVers  configuration.AgentVersionQueries
}

func newVersionsTest(t *testing.T) *versionsTest {
	t.Helper()
	txDB := setup(t)
	test := &versionsTest{
		t:         t,
		txDB:      txDB,
		meshes:    configuration.NewMeshQueries(txDB),
		versions:  configuration.NewMeshVersionQueries(txDB),
		agents:    configuration.NewAgentQueries(txDB),
		agentVers: configuration.NewAgentVersionQueries(txDB),
	}
	test.do(func(ctx context.Context) error {
		provider, err := configuration.NewModelProviderQueries(txDB).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name: "provider", ProviderType: configuration.ModelProviderTypeOpenAI, ProviderConfig: []byte(`{"apiKey":"k"}`),
		})
		if err != nil {
			return err
		}
		profile, err := configuration.NewModelProfileQueries(txDB).CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
			Name: "profile", ProviderID: provider.ID, ProfileConfig: []byte(`{"model":"m"}`),
		})
		if err != nil {
			return err
		}
		set, err := configuration.NewModelSetQueries(txDB).CreateModelSet(ctx, &configuration.ModelSetCreateParams{
			Name: "set", DefaultModelProfileID: profile.ID,
		})
		if err != nil {
			return err
		}
		test.modelSetID = set.ID
		mesh, err := test.meshes.CreateMesh(ctx, &configuration.MeshCreateParams{Name: "mesh", ModelSetID: set.ID})
		if err != nil {
			return err
		}
		test.meshID = mesh.ID
		agent, err := test.agents.CreateAgent(ctx, &configuration.AgentCreateParams{Name: "agent"})
		if err != nil {
			return err
		}
		test.agentID = agent.ID
		_, err = test.newAgentVersion(ctx)
		return err
	})
	return test
}

func (test *versionsTest) do(fn func(ctx context.Context) error) {
	test.t.Helper()
	if _, err := tx.DoTx(context.Background(), test.txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, fn(ctx)
	}); err != nil {
		test.t.Fatal(err)
	}
}

func (test *versionsTest) newAgentVersion(ctx context.Context) (*configuration.AgentVersion, error) {
	return test.agentVers.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
		AgentID:          test.agentID,
		TaskInstructions: optional.Of("Help."),
		ModelComplexity:  optional.Of(model.ComplexityLow),
		InputMessageType: optional.Of(&serializable.TMap{}),
	})
}

// checkConstraint reports whether err is the check constraint named.
func checkConstraint(err error, name string) bool {
	var checkErr *modelg.CheckConstraintError
	return errors.As(err, &checkErr) && checkErr.ConstraintName == name
}

func TestDeletingTheLatestMeshVersionMakesTheNewestLeftLatest(t *testing.T) {
	test := newVersionsTest(t)
	var first, second, third *configuration.MeshVersion
	test.do(func(ctx context.Context) error {
		var err error
		if first, err = test.versions.GetLatestMeshVersion(ctx, test.meshID); err != nil {
			return err
		}
		if second, err = test.versions.CreateMeshVersion(ctx, test.meshID, test.modelSetID); err != nil {
			return err
		}
		third, err = test.versions.CreateMeshVersion(ctx, test.meshID, test.modelSetID)
		return err
	})
	test.do(func(ctx context.Context) error {
		if err := test.versions.DeleteMeshVersion(ctx, third.ID); err != nil {
			return err
		}
		latest, err := test.versions.GetLatestMeshVersion(ctx, test.meshID)
		if err != nil {
			return err
		}
		if latest.ID != second.ID {
			t.Errorf("the latest version is %d, want %d", latest.ID, second.ID)
		}
		// A version that isn't the latest goes without moving it.
		if err := test.versions.DeleteMeshVersion(ctx, first.ID); err != nil {
			return err
		}
		if latest, err = test.versions.GetLatestMeshVersion(ctx, test.meshID); err != nil {
			return err
		}
		if latest.ID != second.ID {
			t.Errorf("after deleting the first version the latest is %d, want %d", latest.ID, second.ID)
		}
		return nil
	})
}

func TestAMeshKeepsItsOnlyVersionUntilTheMeshIsDeleted(t *testing.T) {
	test := newVersionsTest(t)
	test.do(func(ctx context.Context) error {
		only, err := test.versions.GetLatestMeshVersion(ctx, test.meshID)
		if err != nil {
			return err
		}
		if err := test.versions.DeleteMeshVersion(ctx, only.ID); !checkConstraint(err, "chk_mesh_keeps_a_version") {
			t.Errorf("deleting the only version = %v, want chk_mesh_keeps_a_version", err)
		}
		return nil
	})
	test.do(func(ctx context.Context) error {
		if _, err := test.versions.CreateMeshVersion(ctx, test.meshID, test.modelSetID); err != nil {
			return err
		}
		return test.meshes.DeleteMesh(ctx, test.meshID)
	})
}

func TestDeletingTheLatestAgentVersionMakesTheNewestLeftLatest(t *testing.T) {
	test := newVersionsTest(t)
	var second, third *configuration.AgentVersion
	test.do(func(ctx context.Context) error {
		var err error
		if second, err = test.newAgentVersion(ctx); err != nil {
			return err
		}
		third, err = test.newAgentVersion(ctx)
		return err
	})
	test.do(func(ctx context.Context) error {
		if err := test.agentVers.DeleteAgentVersion(ctx, third.ID); err != nil {
			return err
		}
		latest, err := test.agentVers.GetLatestAgentVersion(ctx, test.agentID)
		if err != nil {
			return err
		}
		if latest.ID != second.ID {
			t.Errorf("the latest version is %d, want %d", latest.ID, second.ID)
		}
		return nil
	})
}

func TestAnAgentKeepsItsOnlyVersionUntilTheAgentIsDeleted(t *testing.T) {
	test := newVersionsTest(t)
	test.do(func(ctx context.Context) error {
		only, err := test.agentVers.GetLatestAgentVersion(ctx, test.agentID)
		if err != nil {
			return err
		}
		if err := test.agentVers.DeleteAgentVersion(ctx, only.ID); !checkConstraint(err, "chk_agent_keeps_a_version") {
			t.Errorf("deleting the only version = %v, want chk_agent_keeps_a_version", err)
		}
		return nil
	})
	test.do(func(ctx context.Context) error {
		return test.agents.DeleteAgent(ctx, test.agentID)
	})
}

// A saved mesh version keeps its model set, inputs and links. Only its label
// changes.
func TestASavedMeshVersionCantBeChanged(t *testing.T) {
	test := newVersionsTest(t)
	var version *configuration.MeshVersion
	test.do(func(ctx context.Context) error {
		var err error
		if version, err = test.versions.GetLatestMeshVersion(ctx, test.meshID); err != nil {
			return err
		}
		agentVersion, err := test.agentVers.GetLatestAgentVersion(ctx, test.agentID)
		if err != nil {
			return err
		}
		input, err := configuration.NewInputQueries(test.txDB).CreateInput(ctx, version.ID, "ask", agentVersion.ID)
		if err != nil {
			return err
		}
		if _, err := configuration.NewInputResponseQueries(test.txDB).CreateInputResponse(ctx, input.ID, &configuration.InputResponseCreateParams{
			Name: "answer", Description: "d", MessageType: &serializable.TMap{},
		}); err != nil {
			return err
		}
		other, err := test.agents.CreateAgent(ctx, &configuration.AgentCreateParams{Name: "other"})
		if err != nil {
			return err
		}
		otherVersion, err := test.agentVers.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
			AgentID: other.ID, TaskInstructions: optional.Of("Help."), ModelComplexity: optional.Of(model.ComplexityLow), InputMessageType: optional.Of(&serializable.TMap{}),
		})
		if err != nil {
			return err
		}
		link, err := configuration.NewLinkQueries(test.txDB).CreateLink(ctx, &configuration.LinkCreateParams{
			MeshVersionID: version.ID, FromAgentVersionID: agentVersion.ID, ToAgentVersionID: otherVersion.ID, Name: "ask_other",
		})
		if err != nil {
			return err
		}
		_, err = configuration.NewLinkResponseQueries(test.txDB).CreateLinkResponse(ctx, link.ID, &configuration.LinkResponseCreateParams{
			Name: "reply", Description: "d", MessageType: &serializable.TMap{},
		})
		return err
	})

	for _, update := range []string{
		`UPDATE input SET name = 'renamed'`,
		`UPDATE input_response SET name = 'renamed'`,
		`UPDATE link SET name = 'renamed'`,
		`UPDATE link_response SET name = 'renamed'`,
		`UPDATE mesh_version SET model_set_id = model_set_id + 1`,
	} {
		test.do(func(ctx context.Context) error {
			if _, err := test.txDB.Exec(ctx, update); !checkConstraint(err, "chk_mesh_version_immutable") {
				t.Errorf("%s = %v, want chk_mesh_version_immutable", update, err)
			}
			return nil
		})
	}

	test.do(func(ctx context.Context) error {
		labeled, err := test.versions.LabelMeshVersion(ctx, version.ID, "stable")
		if err != nil {
			return err
		}
		if labeled.Label.Value() != "stable" {
			t.Errorf("label = %v, want stable", labeled.Label)
		}
		return nil
	})
}
