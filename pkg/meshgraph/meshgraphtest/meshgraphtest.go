// Package meshgraphtest stores a mesh version that uses every part of a graph,
// and checks a graph or a trace snapshot read from it, so each way of reading
// them is checked against the same mesh version.
package meshgraphtest

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

func anyMap() *serializable.TMap {
	return &serializable.TMap{AdditionalProperties: optional.Of(true)}
}

// StoreSupportMesh stores a support mesh in db and returns its latest
// version. ctx must hold a transaction that can write.
//
// The mesh has an input to a triage agent, a link from triage to a billing
// agent that answers back, and a link from billing back to triage that
// transfers control. Triage calls one connection's get_invoice tool and a
// particle's invoice tools, and has a memory profile and a task; billing calls
// every tool of the same connection and has a skill with two files. Its model
// set has one rule ahead of the default.
func StoreSupportMesh(t *testing.T, ctx context.Context, db *tx.DB) *configuration.MeshVersion {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	provider, err := configuration.NewModelProviderQueries(db).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
		Name: "anthropic-main", ProviderType: configuration.ModelProviderTypeAnthropic, ProviderConfig: json.RawMessage(`{"baseUrl":"https://api.example.com"}`),
	})
	check(err)
	profileQueries := configuration.NewModelProfileQueries(db)
	fast, err := profileQueries.CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
		Name: "fast", ProviderID: provider.ID, ProfileConfig: json.RawMessage(`{"model":"fast-model"}`),
	})
	check(err)
	careful, err := profileQueries.CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
		Name: "careful", ProviderID: provider.ID, ProfileConfig: json.RawMessage(`{"model":"careful-model"}`),
	})
	check(err)
	modelSet, err := configuration.NewModelSetQueries(db).CreateModelSet(ctx, &configuration.ModelSetCreateParams{
		Name: "support-models", DefaultModelProfileID: fast.ID,
	})
	check(err)
	_, err = configuration.NewModelSetRuleQueries(db).CreateModelSetRule(ctx, &configuration.ModelSetRuleCreateParams{
		ModelSetID: modelSet.ID, Order: 1, Complexity: optional.Of(model.ComplexityHigh),
		MatchTags: []*common.Tag{{Name: "team", Value: "support"}}, ModelProfileID: careful.ID,
	})
	check(err)
	supportMesh, err := configuration.NewMeshQueries(db).CreateMesh(ctx, &configuration.MeshCreateParams{Name: "support", Description: optional.Of("Answers customers."), ModelSetID: modelSet.ID})
	check(err)

	connectionQueries := configuration.NewMcpConnectionQueries(db)
	connection, err := connectionQueries.CreateMcpConnection(ctx, &configuration.McpConnectionCreateParams{
		Name:      "billing-api",
		Transport: &configuration.McpConnectionTransportHTTP{URL: "https://billing.example.com/mcp", AuthenticationType: configuration.McpConnectionAuthenticationTypeNone},
	})
	check(err)
	blobQueries := configuration.NewBlobQueries(db)
	tarball := []byte("not a real tarball")
	tarballBlob, err := blobQueries.CreateBlob(ctx, int64(len(tarball)), optional.Of(tarball), optional.Uninitialized[string]())
	check(err)
	artifact, err := configuration.NewParticleArtifactQueries(db).CreateParticleArtifact(ctx, &configuration.ParticleArtifactCreateParams{
		Name: "invoice-tools", Version: "1.0.0", ManifestJSON: []byte(`{"name":"invoice-tools"}`), BlobID: tarballBlob,
	})
	check(err)
	installed, err := configuration.NewInstalledParticleQueries(db).CreateInstalledParticle(ctx, &configuration.InstalledParticleCreateParams{
		Name: "invoice-tools", ActiveArtifactID: artifact.ID, AcceptedCapabilitiesJSON: []byte(`{}`),
	})
	check(err)
	memoryProfile, err := configuration.NewMemoryInteractionProfileQueries(db).CreateMemoryInteractionProfile(ctx, &configuration.MemoryInteractionProfileCreateParams{
		Name: "customer-history", AllowExpansion: true,
	})
	check(err)
	taskQueries := configuration.NewTaskDefinitionQueries(db)
	collectAddress, err := taskQueries.CreateTaskDefinition(ctx, &configuration.TaskDefinitionCreateParams{
		Name: "collect_address", Description: "Ask the customer for their address.", InputMessageType: anyMap(), OutputMessageType: anyMap(),
	})
	check(err)
	_, err = configuration.NewTaskDefinitionUIFormQueries(db).CreateTaskDefinitionUIForm(ctx, &configuration.TaskDefinitionUIFormCreateParams{
		TaskDefinitionID: collectAddress.ID, Type: "json-forms", Definition: `{"type":"Control","scope":"#/properties/street"}`,
	})
	check(err)
	refunds, err := configuration.NewSkillQueries(db).CreateSkill(ctx, &configuration.SkillCreateParams{
		Name: "refunds", DeclaredName: "refunds", Description: "Issue refunds.", Instructions: "Check the invoice first.",
	})
	check(err)
	skillFileQueries := configuration.NewSkillFileQueries(db)
	for _, path := range []string{"policy.md", "examples/partial.md"} {
		content, err := blobQueries.CreateBlob(ctx, 3, optional.Of([]byte("...")), optional.Uninitialized[string]())
		check(err)
		_, err = skillFileQueries.CreateSkillFile(ctx, &configuration.SkillFileCreateParams{SkillID: refunds.ID, Path: path, BlobID: content})
		check(err)
	}

	agentQueries := configuration.NewAgentQueries(db)
	agentVersionQueries := configuration.NewAgentVersionQueries(db)
	triage, err := agentQueries.CreateAgent(ctx, &configuration.AgentCreateParams{Name: "triage", Description: optional.Of("Routes the customer.")})
	check(err)
	triageVersion, err := agentVersionQueries.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
		AgentID:            triage.ID,
		Identity:           optional.Of("Triage"),
		TaskInstructions:   optional.Of("Route the customer."),
		Tags:               optional.Of([]*common.Tag{{Name: "team", Value: "support"}}),
		ModelComplexity:    optional.Of(model.ComplexityLow),
		InputMessageType:   optional.Of(anyMap()),
		SendThinkingToUser: optional.Of(true),
	})
	check(err)
	billing, err := agentQueries.CreateAgent(ctx, &configuration.AgentCreateParams{Name: "billing"})
	check(err)
	billingVersion, err := agentVersionQueries.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
		AgentID:            billing.ID,
		TaskInstructions:   optional.Of("Answer billing questions."),
		ModelComplexity:    optional.Of(model.ComplexityHigh),
		InputMessageType:   optional.Of(anyMap()),
		SendMessagesToUser: optional.Of(true),
	})
	check(err)

	connectionAssociations := configuration.NewMcpConnectionAgentAssociationQueries(db)
	_, err = connectionAssociations.CreateMcpConnectionAgentVersionAssociation(ctx, &configuration.McpConnectionAgentVersionAssociationCreateParams{
		AgentVersionID: triageVersion.ID, McpConnectionID: connection.ID,
		ToolFilter: &configuration.McpConnectionToolFilterSpec{FilterType: configuration.McpConnectionToolFilterTypeList, ToolList: []string{"get_invoice"}},
	})
	check(err)
	_, err = connectionAssociations.CreateMcpConnectionAgentVersionAssociation(ctx, &configuration.McpConnectionAgentVersionAssociationCreateParams{
		AgentVersionID: billingVersion.ID, McpConnectionID: connection.ID,
	})
	check(err)
	_, err = configuration.NewParticleAgentAssociationQueries(db).CreateParticleAgentAssociation(ctx, &configuration.ParticleAgentAssociationCreateParams{
		AgentVersionID: triageVersion.ID, InstalledParticleID: installed.ID,
		ToolFilter: &configuration.InstalledParticleToolFilterSpec{FilterType: configuration.InstalledParticleToolFilterTypePattern, ToolPattern: "^invoice_"},
	})
	check(err)
	_, err = configuration.NewMemoryInteractionProfileAgentAssociationQueries(db).CreateMemoryInteractionProfileAgentAssociation(ctx, &configuration.MemoryInteractionProfileAgentAssociationCreateParams{
		AgentVersionID: triageVersion.ID, MemoryInteractionProfileID: memoryProfile.ID,
	})
	check(err)
	_, err = configuration.NewTaskAgentAssociationQueries(db).CreateTaskAgentAssociation(ctx, &configuration.TaskAgentAssociationCreateParams{
		AgentVersionID: triageVersion.ID, TaskDefinitionID: collectAddress.ID,
	})
	check(err)
	_, err = configuration.NewSkillAgentAssociationQueries(db).CreateSkillAgentAssociation(ctx, &configuration.SkillAgentAssociationCreateParams{
		AgentVersionID: billingVersion.ID, SkillID: refunds.ID,
	})
	check(err)

	meshVersion, err := configuration.NewMeshVersionQueries(db).GetLatestMeshVersion(ctx, supportMesh.ID)
	check(err)
	support, err := configuration.NewInputQueries(db).CreateInput(ctx, meshVersion.ID, "support", triageVersion.ID)
	check(err)
	inputResponses := configuration.NewInputResponseQueries(db)
	for _, name := range []string{"answer", "escalate"} {
		_, err = inputResponses.CreateInputResponse(ctx, support.ID, &configuration.InputResponseCreateParams{Name: name, Description: "The " + name + ".", MessageType: anyMap()})
		check(err)
	}
	linkQueries := configuration.NewLinkQueries(db)
	askBilling, err := linkQueries.CreateLink(ctx, &configuration.LinkCreateParams{
		MeshVersionID: meshVersion.ID, FromAgentVersionID: triageVersion.ID, ToAgentVersionID: billingVersion.ID, Name: "ask_billing", Description: optional.Of("Ask billing."),
	})
	check(err)
	_, err = configuration.NewLinkResponseQueries(db).CreateLinkResponse(ctx, askBilling.ID, &configuration.LinkResponseCreateParams{
		Name: "billing_answer", Description: "What billing said.", MessageType: anyMap(),
	})
	check(err)
	_, err = linkQueries.CreateLink(ctx, &configuration.LinkCreateParams{
		MeshVersionID: meshVersion.ID, FromAgentVersionID: billingVersion.ID, ToAgentVersionID: triageVersion.ID, Name: "hand_back", TransfersControl: true,
	})
	check(err)

	return meshVersion
}

// CheckSupportMeshSnapshot checks that snapshot is what a trace records of
// the mesh version StoreSupportMesh stored.
func CheckSupportMeshSnapshot(t *testing.T, meshVersion *configuration.MeshVersion, snapshot *trace.MeshSnapshot) {
	t.Helper()
	if snapshot.ID != meshVersion.MeshID.Encode() || snapshot.Name != "support" || snapshot.Description.Value() != "Answers customers." ||
		snapshot.VersionID != meshVersion.ID.Encode() || snapshot.VersionOrdinal != meshVersion.Ordinal ||
		snapshot.ModelSetID != meshVersion.ModelSetID.Encode() {
		t.Errorf("the snapshot's mesh is %+v, want the support mesh at version %d", snapshot, meshVersion.ID)
	}
	if len(snapshot.Agents) != 2 || len(snapshot.Inputs) != 1 || len(snapshot.Links) != 2 {
		t.Fatalf("the snapshot has %d agents, %d inputs and %d links, want 2, 1 and 2", len(snapshot.Agents), len(snapshot.Inputs), len(snapshot.Links))
	}
	agents := map[string]trace.AgentSnapshot{}
	for _, agent := range snapshot.Agents {
		agents[agent.Name] = agent
	}
	triage, billing := agents["triage"], agents["billing"]
	if triage.Description.Value() != "Routes the customer." || triage.Identity.Value() != "Triage" || triage.TaskInstructions != "Route the customer." ||
		triage.Label.HasValue() || triage.InputMessageType.TMap == nil {
		t.Errorf("triage is %+v", triage)
	}
	if billing.Description.HasValue() || billing.Identity.HasValue() || billing.TaskInstructions != "Answer billing questions." {
		t.Errorf("billing is %+v", billing)
	}

	input := snapshot.Inputs[0]
	inputResponses := map[string]trace.InputResponseSnapshot{}
	for _, response := range input.Responses {
		inputResponses[response.Name] = response
	}
	answer, escalate := inputResponses["answer"], inputResponses["escalate"]
	if input.Name != "support" || input.AgentID != triage.ID || input.AgentVersionID != triage.VersionID || len(input.Responses) != 2 ||
		answer.ID == "" || answer.Description.Value() != "The answer." || answer.MessageType.TMap == nil || escalate.ID == "" {
		t.Errorf("the input is %+v", input)
	}
	links := map[string]trace.LinkSnapshot{}
	for _, link := range snapshot.Links {
		links[link.Name] = link
	}
	askBilling, handBack := links["ask_billing"], links["hand_back"]
	if askBilling.FromAgentID != triage.ID || askBilling.ToAgentID != billing.ID || askBilling.FromAgentVersionID != triage.VersionID ||
		askBilling.ToAgentVersionID != billing.VersionID || askBilling.Description.Value() != "Ask billing." || askBilling.TransfersControl ||
		len(askBilling.Responses) != 1 || askBilling.Responses[0].Name != "billing_answer" || askBilling.Responses[0].ID == "" ||
		askBilling.Responses[0].Description.Value() != "What billing said." {
		t.Errorf("ask_billing is %+v", askBilling)
	}
	if handBack.FromAgentID != billing.ID || handBack.ToAgentID != triage.ID || !handBack.TransfersControl || handBack.Description.HasValue() || len(handBack.Responses) != 0 {
		t.Errorf("hand_back is %+v", handBack)
	}
}

// CheckSupportMeshGraph checks that graph is the one StoreSupportMesh stored.
func CheckSupportMeshGraph(t *testing.T, graph *meshgraph.Graph) {
	t.Helper()
	if len(graph.Inputs) != 1 || len(graph.Links) != 2 || len(graph.AgentVersions) != 2 {
		t.Fatalf("graph has %d inputs, %d links and %d agent versions, want 1, 2 and 2", len(graph.Inputs), len(graph.Links), len(graph.AgentVersions))
	}
	input := graph.Inputs[0]
	if input.Name != "support" || !slices.Equal(responseNames(input.Responses), []string{"answer", "escalate"}) {
		t.Errorf("input %q with responses %v, want support with answer and escalate", input.Name, responseNames(input.Responses))
	}
	triage := graph.AgentVersions[input.AgentVersionID]
	if triage == nil {
		t.Fatalf("the input's agent version %s is not in the graph", input.AgentVersionID)
	}

	links := map[string]*meshgraph.Link{}
	for _, link := range graph.Links {
		links[link.Name] = link
	}
	askBilling, handBack := links["ask_billing"], links["hand_back"]
	if askBilling == nil || handBack == nil {
		t.Fatalf("links %v, want ask_billing and hand_back", links)
	}
	if askBilling.FromAgentVersionID != triage.ID || askBilling.TransfersControl || askBilling.Description != "Ask billing." ||
		!slices.Equal(responseNames(askBilling.Responses), []string{"billing_answer"}) {
		t.Errorf("ask_billing is %+v", askBilling)
	}
	billing := graph.AgentVersions[askBilling.ToAgentVersionID]
	if billing == nil {
		t.Fatalf("ask_billing's target %s is not in the graph", askBilling.ToAgentVersionID)
	}
	if handBack.FromAgentVersionID != billing.ID || handBack.ToAgentVersionID != triage.ID || !handBack.TransfersControl || len(handBack.Responses) != 0 {
		t.Errorf("hand_back is %+v", handBack)
	}

	if triage.Identity != "Triage" || triage.TaskInstructions != "Route the customer." || triage.Tags["team"] != "support" ||
		triage.ModelComplexity != model.ComplexityLow || !triage.SendThinkingToUser || triage.SendMessagesToUser || triage.InputMessageType == nil {
		t.Errorf("triage is %+v", triage)
	}
	if billing.TaskInstructions != "Answer billing questions." || billing.ModelComplexity != model.ComplexityHigh ||
		billing.SendThinkingToUser || !billing.SendMessagesToUser || len(billing.Tags) != 0 {
		t.Errorf("billing is %+v", billing)
	}

	if len(triage.McpConnections) != 1 || len(billing.McpConnections) != 1 {
		t.Fatalf("triage has %d connections and billing %d, want 1 each", len(triage.McpConnections), len(billing.McpConnections))
	}
	triageConnection, billingConnection := triage.McpConnections[0], billing.McpConnections[0]
	if triageConnection.Name != "billing-api" || triageConnection.ToolFilter == nil ||
		triageConnection.ToolFilter.FilterType != configuration.McpConnectionToolFilterTypeList || !slices.Equal(triageConnection.ToolFilter.ToolList, []string{"get_invoice"}) {
		t.Errorf("triage's connection is %+v with filter %+v", triageConnection, triageConnection.ToolFilter)
	}
	if billingConnection.ID != triageConnection.ID || billingConnection.Name != "billing-api" ||
		(billingConnection.ToolFilter != nil && billingConnection.ToolFilter.FilterType != configuration.McpConnectionToolFilterTypeNone) {
		t.Errorf("billing's connection is %+v with filter %+v", billingConnection, billingConnection.ToolFilter)
	}

	if len(triage.Particles) != 1 || triage.Particles[0].Name != "invoice-tools" || triage.Particles[0].InstalledParticleID == "" ||
		triage.Particles[0].ToolFilter == nil || triage.Particles[0].ToolFilter.ToolPattern != "^invoice_" {
		t.Errorf("triage's particles are %+v", triage.Particles)
	}
	if len(triage.MemoryProfiles) != 1 || triage.MemoryProfiles[0].Name != "customer-history" || !triage.MemoryProfiles[0].AllowExpansion {
		t.Errorf("triage's memory profiles are %+v", triage.MemoryProfiles)
	}
	if len(triage.Tasks) != 1 || triage.Tasks[0].Name != "collect_address" || triage.Tasks[0].Description != "Ask the customer for their address." ||
		triage.Tasks[0].InputMessageType == nil || triage.Tasks[0].OutputType == nil ||
		len(triage.Tasks[0].UIForms) != 1 || triage.Tasks[0].UIForms[0].Type != "json-forms" {
		t.Errorf("triage's tasks are %+v", triage.Tasks)
	}
	if len(billing.Skills) != 1 || billing.Skills[0].Name != "refunds" || billing.Skills[0].Instructions != "Check the invoice first." {
		t.Fatalf("billing's skills are %+v", billing.Skills)
	}
	paths := slices.Clone(billing.Skills[0].FilePaths)
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"examples/partial.md", "policy.md"}) {
		t.Errorf("the refunds skill has files %v", paths)
	}
	if len(billing.Particles) != 0 || len(billing.MemoryProfiles) != 0 || len(billing.Tasks) != 0 || len(triage.Skills) != 0 {
		t.Errorf("billing has particles %v, profiles %v, tasks %v; triage has skills %v; want none", billing.Particles, billing.MemoryProfiles, billing.Tasks, triage.Skills)
	}

	if len(graph.ModelSetRules) != 2 {
		t.Fatalf("model set rules %+v, want the high rule and the default", graph.ModelSetRules)
	}
	high, fallback := graph.ModelSetRules[0], graph.ModelSetRules[1]
	if high.Complexity != optional.Of(model.ComplexityHigh) || len(high.MatchTags) != 1 || high.MatchTags[0].Name != "team" ||
		profileModel(t, high.ProfileConfig) != "careful-model" || high.ProviderID == "" || high.ProviderType != model.ProviderTypeAnthropic {
		t.Errorf("the first rule is %+v", high)
	}
	if fallback.Complexity.HasValue() || len(fallback.MatchTags) != 0 || profileModel(t, fallback.ProfileConfig) != "fast-model" || fallback.ProviderID != high.ProviderID {
		t.Errorf("the default rule is %+v", fallback)
	}
}

// profileModel is the model a stored profile config names. Databases may
// store the config with other spacing.
func profileModel(t *testing.T, profileConfig json.RawMessage) string {
	t.Helper()
	var config struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(profileConfig, &config); err != nil {
		t.Fatalf("read profile config %s: %v", profileConfig, err)
	}
	return config.Model
}

func responseNames[T any](responses []*meshgraph.Response[T]) []string {
	var names []string
	for _, r := range responses {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	return names
}
