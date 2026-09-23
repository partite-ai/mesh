package graph

import (
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

func agentNamed(name string) *model.NewAgent {
	return &model.NewAgent{Name: name}
}

func byName(name string) graphql.Omittable[*string] {
	return graphql.OmittableOf(&name)
}

func byID(id int64) graphql.Omittable[*common.EntityID[configuration.Agent]] {
	held := common.EntityID[configuration.Agent](id)
	return graphql.OmittableOf(&held)
}

// A mesh is read whole before any of it is written, so what it says about the
// agents it creates has to hold together.
func TestANewMeshIsCheckedBeforeItIsWritten(t *testing.T) {
	agents := graphql.OmittableOf([]*model.NewAgent{agentNamed("triage"), agentNamed("billing")})

	for _, tc := range []struct {
		name string
		mesh model.NewMesh
		want string
	}{
		{
			name: "a mesh whose links and inputs name its agents",
			mesh: model.NewMesh{
				Agents: agents,
				Inputs: graphql.OmittableOf([]*model.NewMeshInput{
					{Name: "ask", AgentName: byName("triage")},
				}),
				Links: graphql.OmittableOf([]*model.NewMeshLink{
					{Name: "escalate", FromAgentName: byName("triage"), ToAgentName: byName("billing")},
					{Name: "outside", FromAgentName: byName("triage"), ToAgentID: byID(7)},
				}),
			},
		},
		{
			name: "two agents of one name",
			mesh: model.NewMesh{
				Agents: graphql.OmittableOf([]*model.NewAgent{
					agentNamed("triage"), agentNamed("triage"),
				}),
			},
			want: `two agents of this mesh are named "triage"`,
		},
		{
			name: "a link that names an agent the mesh does not create",
			mesh: model.NewMesh{
				Agents: agents,
				Links: graphql.OmittableOf([]*model.NewMeshLink{
					{Name: "escalate", FromAgentName: byName("triage"), ToAgentName: byName("refunds")},
				}),
			},
			want: `the link escalate names the agent "refunds", which this mesh does not create`,
		},
		{
			name: "an input that names no agent",
			mesh: model.NewMesh{
				Agents: agents,
				Inputs: graphql.OmittableOf([]*model.NewMeshInput{{Name: "ask"}}),
			},
			want: "the input ask names no agent",
		},
		{
			name: "a link end that names an agent two ways",
			mesh: model.NewMesh{
				Agents: agents,
				Links: graphql.OmittableOf([]*model.NewMeshLink{
					{
						Name: "escalate", FromAgentName: byName("triage"),
						ToAgentName: byName("billing"), ToAgentID: byID(7),
					},
				}),
			},
			want: "the link escalate names an agent by identity and by name, and takes one of them",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkNewMesh(tc.mesh)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("checkNewMesh() = %v, want the mesh to hold together", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("checkNewMesh() = nil, want %q", tc.want)
			}
			if err.Error() != tc.want {
				t.Errorf("checkNewMesh() = %q, want %q", err, tc.want)
			}
		})
	}
}

// An agent created with the mesh is linked at the version it was created with.
// One named by identity is linked at the version it is on, which the write
// reads for itself.
func TestTheAgentOfALinkIsReadByNameOrByIdentity(t *testing.T) {
	agents := map[string]meshAgent{
		"triage": {id: 1, version: 11},
	}

	got, err := meshAgentOf(agents, graphql.Omittable[*common.EntityID[configuration.Agent]]{},
		byName("triage"), "link escalate")
	if err != nil {
		t.Fatalf("meshAgentOf() = %v", err)
	}
	if got.id != 1 || got.version != 11 {
		t.Errorf("the agent reads %+v, want the one the mesh created", got)
	}

	got, err = meshAgentOf(agents, byID(7),
		graphql.Omittable[*string]{}, "link escalate")
	if err != nil {
		t.Fatalf("meshAgentOf() = %v", err)
	}
	if got.id != 7 || got.version != 0 {
		t.Errorf("the agent reads %+v, want the identity given and no version", got)
	}

	if _, err := meshAgentOf(agents, graphql.Omittable[*common.EntityID[configuration.Agent]]{},
		byName("refunds"), "link escalate"); err == nil {
		t.Error("meshAgentOf() = nil, want an error for an agent the mesh does not hold")
	}
}
