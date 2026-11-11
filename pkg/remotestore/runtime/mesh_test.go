package runtime

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

const anyMapSchema = `{"type":"object","properties":{}}`

// supportMeshInfo is a mesh version as the cloud sends it: an input to triage,
// which can ask billing, with what each agent is given.
func supportMeshInfo() *remotestore.MeshVersionInfo {
	return &remotestore.MeshVersionInfo{
		MeshID:        "mesh_1",
		MeshVersionID: "mver_1",
		Agents: []*remotestore.AgentVersionInfo{
			{
				AgentVersionID:     "triage",
				Identity:           "Triage",
				TaskInstructions:   "Route the customer.",
				Tags:               map[string]string{"team": "support"},
				ModelComplexity:    remotestore.FromModelComplexity(model.ComplexityLow),
				InputMessageType:   json.RawMessage(anyMapSchema),
				SendThinkingToUser: optional.Of(true),
				McpConnections: []*remotestore.McpConnectionAssociationInfo{{
					McpConnectionID: "conn_1", McpConnectionName: "billing-api",
					FilterType: configuration.McpConnectionToolFilterTypeList, ToolNames: []string{"get_invoice"},
				}},
				Particles: []*remotestore.ParticleAgentAssociationInfo{
					{InstalledParticleID: "ip_1", InstalledParticleName: "invoice-tools", FilterType: configuration.InstalledParticleToolFilterTypePattern, ToolNamePattern: "^invoice_"},
					{InstalledParticleID: "ip_2", InstalledParticleName: "notes", FilterType: configuration.InstalledParticleToolFilterTypeNone},
				},
				Tasks: []*remotestore.TaskDefinitionInfo{{
					Name: "collect_address", InputMessageType: json.RawMessage(anyMapSchema), OutputMessageType: json.RawMessage(anyMapSchema),
					UIForms: []*remotestore.TaskUIFormInfo{{Type: "json-forms", Definition: "{}"}},
				}},
				MemoryProfiles: []*remotestore.MemoryInteractionProfileInfo{{MemoryInteractionProfileID: "mip_1", Name: "customer-history"}},
			},
			{
				AgentVersionID:   "billing",
				TaskInstructions: "Answer billing questions.",
				ModelComplexity:  remotestore.FromModelComplexity(model.ComplexityHigh),
				InputMessageType: json.RawMessage(anyMapSchema),
				Skills:           []*remotestore.SkillInfo{{SkillID: "skill_1", Name: "refunds", FilePaths: []string{"policy.md"}}},
			},
		},
		Inputs: []*remotestore.InputInfo{{
			InputID: "in_1", Name: "support", TargetAgent: "triage",
			Responses: []*remotestore.ResponseMessageType{{Name: "answer", MessageType: json.RawMessage(anyMapSchema)}},
		}},
		Links: []*remotestore.LinkInfo{{
			LinkID: "link_1", Name: "ask_billing", Description: "Ask billing.", SourceAgent: "triage", TargetAgent: "billing",
			Responses: []*remotestore.ResponseMessageType{{Name: "billing_answer", MessageType: json.RawMessage(anyMapSchema)}},
		}},
	}
}

func TestTheMeshVersionTheCloudSentBecomesItsGraph(t *testing.T) {
	graph, err := graphOf(supportMeshInfo())
	if err != nil {
		t.Fatal(err)
	}
	if graph.MeshID != "mesh_1" || len(graph.Inputs) != 1 || len(graph.Links) != 1 || len(graph.AgentVersions) != 2 {
		t.Fatalf("graph is %+v", graph)
	}
	if input := graph.Inputs[0]; input.AgentVersionID != "triage" || len(input.Responses) != 1 || input.Responses[0].MessageType == nil {
		t.Errorf("input is %+v", input)
	}
	if link := graph.Links[0]; link.FromAgentVersionID != "triage" || link.ToAgentVersionID != "billing" || link.Description != "Ask billing." || len(link.Responses) != 1 {
		t.Errorf("link is %+v", link)
	}

	triage := graph.AgentVersions["triage"]
	if triage.Identity != "Triage" || triage.Tags["team"] != "support" || triage.ModelComplexity != model.ComplexityLow ||
		!triage.SendThinkingToUser || triage.SendMessagesToUser || triage.InputMessageType == nil {
		t.Errorf("triage is %+v", triage)
	}
	if c := triage.McpConnections[0]; c.ID != "conn_1" || c.Name != "billing-api" || c.ToolFilter.FilterType != configuration.McpConnectionToolFilterTypeList || c.ToolFilter.ToolList[0] != "get_invoice" {
		t.Errorf("triage's connection is %+v with filter %+v", c, c.ToolFilter)
	}
	if p := triage.Particles[0]; p.InstalledParticleID != "ip_1" || p.Name != "invoice-tools" || p.ToolFilter == nil || p.ToolFilter.ToolPattern != "^invoice_" {
		t.Errorf("triage's first particle is %+v", p)
	}
	if p := triage.Particles[1]; p.ToolFilter != nil {
		t.Errorf("a particle with no filter has filter %+v, want every tool", p.ToolFilter)
	}
	if len(triage.Tasks) != 1 || triage.Tasks[0].OutputType == nil || len(triage.Tasks[0].UIForms) != 1 {
		t.Errorf("triage's tasks are %+v", triage.Tasks)
	}
	if len(triage.MemoryProfiles) != 1 || triage.MemoryProfiles[0].Name != "customer-history" {
		t.Errorf("triage's memory profiles are %+v", triage.MemoryProfiles)
	}
	if billing := graph.AgentVersions["billing"]; len(billing.Skills) != 1 || billing.Skills[0].Name != "refunds" || billing.ModelComplexity != model.ComplexityHigh {
		t.Errorf("billing is %+v", billing)
	}
}

func TestAMessageTypeThatIsNotAMapIsRefused(t *testing.T) {
	info := supportMeshInfo()
	info.Links[0].Responses[0].MessageType = json.RawMessage(`{"type":"string"}`)
	_, err := graphOf(info)
	if err == nil || !strings.Contains(err.Error(), `link "ask_billing"`) || !strings.Contains(err.Error(), "must be a map") {
		t.Fatalf("got %v, want the link's response refused as not a map", err)
	}
}
