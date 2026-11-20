package meshgraph

import (
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// A snapshot has what the graph has of the mesh version, sorted by ID. Text
// the graph has empty, such as an identity, is unset.
func TestASnapshotIsWhatTheGraphHasSortedByID(t *testing.T) {
	graph := twoAgentGraph()
	graph.MeshName, graph.MeshDescription = "support", optional.Of("Answers customers.")
	graph.VersionID, graph.VersionOrdinal, graph.ModelSetID = "mshv_1", 3, "mset_1"
	triage, billing := graph.AgentVersions["triage"], graph.AgentVersions["billing"]
	triage.AgentID, triage.AgentName, triage.Ordinal, triage.Label = "agt_triage", "triage", 2, optional.Of("stable")
	billing.AgentID, billing.AgentName, billing.Identity = "agt_billing", "billing", "Billing"
	graph.Inputs[0].Responses = []*Response[configuration.InputResponse]{response[configuration.InputResponse]("escalate"), response[configuration.InputResponse]("answer")}
	graph.Links = append(graph.Links, &Link{ID: "link_0", Name: "hand_back", FromAgentVersionID: "billing", ToAgentVersionID: "triage", TransfersControl: true})

	snapshot := graph.BuildSnapshot()
	if snapshot.ID != "mesh_1" || snapshot.Name != "support" || snapshot.Description.Value() != "Answers customers." ||
		snapshot.VersionID != "mshv_1" || snapshot.VersionOrdinal != 3 || snapshot.ModelSetID != "mset_1" {
		t.Errorf("the snapshot's mesh is %+v", snapshot)
	}
	if len(snapshot.Agents) != 2 || snapshot.Agents[0].ID != "agt_billing" || snapshot.Agents[1].ID != "agt_triage" {
		t.Fatalf("the agents are %+v, want billing then triage", snapshot.Agents)
	}
	if agent := snapshot.Agents[1]; agent.VersionID != "triage" || agent.Name != "triage" || agent.Ordinal != 2 ||
		agent.Label.Value() != "stable" || agent.Identity.HasValue() || agent.InputMessageType.TMap == nil {
		t.Errorf("triage is %+v", agent)
	}
	if agent := snapshot.Agents[0]; agent.Identity.Value() != "Billing" {
		t.Errorf("billing is %+v", agent)
	}
	input := snapshot.Inputs[0]
	if input.ID != "in_1" || input.AgentID != "agt_triage" || input.AgentVersionID != "triage" || len(input.Responses) != 2 ||
		input.Responses[0].ID != "answer" || input.Responses[1].ID != "escalate" || input.Responses[0].MessageType.TMap == nil {
		t.Errorf("the input is %+v", input)
	}
	if len(snapshot.Links) != 2 || snapshot.Links[0].ID != "link_0" || snapshot.Links[1].ID != "link_1" {
		t.Fatalf("the links are %+v, want link_0 then link_1", snapshot.Links)
	}
	if handBack := snapshot.Links[0]; handBack.FromAgentID != "agt_billing" || handBack.ToAgentID != "agt_triage" ||
		!handBack.TransfersControl || handBack.Description.HasValue() || len(handBack.Responses) != 0 {
		t.Errorf("hand_back is %+v", handBack)
	}
	if askBilling := snapshot.Links[1]; askBilling.FromAgentID != "agt_triage" || askBilling.ToAgentID != "agt_billing" ||
		len(askBilling.Responses) != 1 || askBilling.Responses[0].ID != "billing_answer" {
		t.Errorf("ask_billing is %+v", askBilling)
	}
}
