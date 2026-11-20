package meshgraph

import (
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func anyMap() *serializable.TMap {
	return &serializable.TMap{AdditionalProperties: optional.Of(true)}
}

func response[T any](name string) *Response[T] {
	return &Response[T]{ID: common.EncodedID[T](name), Name: name, MessageType: anyMap()}
}

func newTestBuilder() *Builder {
	return NewBuilder(credential.NewStoreService(credential.NewMemoryStore(), nil), mcp.NewGateway(nil, nil, nil),
		nil, nil, nil, nil, nil, nil, nil, 10, 10, 5, nil)
}

// twoAgentGraph has an input to a triage agent, which can ask a billing agent
// and get an answer back.
func twoAgentGraph() *Graph {
	return &Graph{
		MeshID: "mesh_1",
		AgentVersions: map[configuration.EncodedAgentVersionID]*AgentVersion{
			"triage":  {ID: "triage", InputMessageType: anyMap()},
			"billing": {ID: "billing", InputMessageType: anyMap()},
		},
		Inputs: []*Input{{ID: "in_1", Name: "support", AgentVersionID: "triage", Responses: []*Response[configuration.InputResponse]{response[configuration.InputResponse]("answer"), response[configuration.InputResponse]("escalate")}}},
		Links: []*Link{{
			ID: "link_1", Name: "ask_billing", FromAgentVersionID: "triage", ToAgentVersionID: "billing",
			Responses: []*Response[configuration.LinkResponse]{response[configuration.LinkResponse]("billing_answer")},
		}},
	}
}

func TestAGraphBuildsAMeshWithItsInputs(t *testing.T) {
	built, err := newTestBuilder().Build(twoAgentGraph(), nil)
	if err != nil {
		t.Fatal(err)
	}
	intents := built.Intents()
	if len(intents) != 1 || intents[0].Name != "support" {
		t.Fatalf("intents %+v, want the support input", intents)
	}
	var names []string
	for _, r := range intents[0].Responses {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"answer", "escalate"}) {
		t.Errorf("responses %v, want answer and escalate", names)
	}
}

func TestAGraphThatCannotBeBuiltSaysWhy(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Graph)
		want   string
	}{
		{"a link to an agent version the graph lacks", func(g *Graph) { g.Links[0].ToAgentVersionID = "refunds" }, "agent version refunds"},
		{"an input to an agent version the graph lacks", func(g *Graph) { g.Inputs[0].AgentVersionID = "refunds" }, "agent version refunds"},
		{"an input with no responses", func(g *Graph) { g.Inputs[0].Responses = nil }, `mesh input "support" has no responses`},
		{"a link with no responses", func(g *Graph) { g.Links[0].Responses = nil }, "link link_1 does not have any responses"},
		{"two skills with one name", func(g *Graph) {
			g.AgentVersions["billing"].Skills = []skill.Skill{{ID: "s1", Name: "refund"}, {ID: "s2", Name: "refund"}}
		}, `two skills named "refund"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			graph := twoAgentGraph()
			test.change(graph)
			_, err := newTestBuilder().Build(graph, nil)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want an error containing %q", err, test.want)
			}
		})
	}
}

func TestALinkThatTransfersControlNeedsNoResponses(t *testing.T) {
	graph := twoAgentGraph()
	graph.Links[0].TransfersControl = true
	graph.Links[0].Responses = nil
	if _, err := newTestBuilder().Build(graph, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAConnectionGivesTheToolsItsFilterAllows(t *testing.T) {
	tools := []*mcp.ToolDefinition{{Name: "get_invoice"}, {Name: "list_invoices"}, {Name: "refund"}}
	tests := []struct {
		name   string
		filter *configuration.McpConnectionToolFilterSpec
		want   []string
	}{
		{"no filter", nil, []string{"get_invoice", "list_invoices", "refund"}},
		{"a filter of type none", &configuration.McpConnectionToolFilterSpec{FilterType: configuration.McpConnectionToolFilterTypeNone}, []string{"get_invoice", "list_invoices", "refund"}},
		{"a list", &configuration.McpConnectionToolFilterSpec{FilterType: configuration.McpConnectionToolFilterTypeList, ToolList: []string{"refund", "missing"}}, []string{"refund"}},
		{"a pattern", &configuration.McpConnectionToolFilterSpec{FilterType: configuration.McpConnectionToolFilterTypePattern, ToolPattern: "invoice"}, []string{"get_invoice", "list_invoices"}},
		{"a pattern that does not compile", &configuration.McpConnectionToolFilterSpec{FilterType: configuration.McpConnectionToolFilterTypePattern, ToolPattern: "("}, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			selector := &mcpConnectionToolSelector{connection: &McpConnection{ID: "conn_1", ToolFilter: test.filter}}
			var got []string
			for _, tool := range selector.SelectTools(tools) {
				got = append(got, tool.Name)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}
