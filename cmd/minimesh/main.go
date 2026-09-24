package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"

	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/runtime/agent"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/all"
	"github.com/partite-ai/mesh/pkg/serializable"
)

//go:embed schema
var schemaFS embed.FS

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	cancel()

	os.Exit(0)
}

func run(ctx context.Context) error {
	inputFile, err := os.Open("input.yaml")
	if err != nil {
		return fmt.Errorf("failed to open input file: %w", err)
	}
	defer inputFile.Close()

	var input struct {
		InputName string `yaml:"inputName"`
		Value     any    `yaml:"value"`
	}
	dec := yaml.NewDecoder(inputFile)
	if err := dec.Decode(&input); err != nil {
		return fmt.Errorf("failed to decode input file: %w", err)
	}

	meshFile, err := os.Open("mesh.yaml")
	if err != nil {
		return fmt.Errorf("failed to open mesh file: %w", err)
	}
	defer meshFile.Close()
	dec = yaml.NewDecoder(meshFile)
	var target map[string]any
	if err := dec.Decode(&target); err != nil {
		return fmt.Errorf("failed to decode mesh file: %w", err)
	}

	jsonContent, err := json.Marshal(target)
	if err != nil {
		return fmt.Errorf("failed to marshal mesh file: %w", err)
	}

	compiler := jsonschema.NewCompiler()
	schemas, err := schemaFS.ReadDir("schema")
	if err != nil {
		return fmt.Errorf("failed to read schema directory: %w", err)
	}

	for _, schema := range schemas {
		schemaFile, err := schemaFS.Open("schema/" + schema.Name())
		if err != nil {
			return fmt.Errorf("failed to open schema file: %w", err)
		}
		defer schemaFile.Close()
		var content map[string]any
		err = json.NewDecoder(schemaFile).Decode(&content)
		if err != nil {
			return fmt.Errorf("failed to decode schema file: %w", err)
		}
		if err := compiler.AddResource("https://partite.ai/minimesh/schema/"+schema.Name(), content); err != nil {
			return fmt.Errorf("failed to add schema file: %w", err)
		}
	}

	schema, err := compiler.Compile("https://partite.ai/minimesh/schema/mesh.json")
	if err != nil {
		return fmt.Errorf("failed to compile schema: %w", err)
	}

	if err := schema.Validate(target); err != nil {
		return fmt.Errorf("failed to validate mesh file: %w", err)
	}

	defs, err := UnmarshalDefs(jsonContent)
	if err != nil {
		return fmt.Errorf("failed to unmarshal defs: %w", err)
	}

	convoStore := &memConversationStore{
		conversations: make(map[string]*memConversation),
	}
	convo := &memConversation{
		id:          "1",
		requests:    make(map[conversation.RequestID]chan conversation.RequestOutput),
		checkpoints: make(map[string]*memCheckpoint),
	}
	convoStore.conversations[convo.id] = convo

	mcpServers := make(map[string]any)
	for id, server := range defs.McpServers {
		mcpServers[id] = server.Server
	}
	mcpConnStore := &mcpConnectionStore{
		mcpServers: mcpServers,
	}
	mcpGateway := mcp.NewGateway(mcpConnStore, mcp.NewMemorySessionCache(5*time.Minute), nil)

	var builder mesh.Builder

	agentsByID := make(map[string]*mesh.AgentNodeBuilder)
	for _, a := range defs.Agents {
		selectors := make([]mcp.ConnectionToolSelector, 0, len(a.McpServers))
		for _, serverID := range a.McpServers {
			selectors = append(selectors, mcp.ConnectionIDConnectionToolSelector(serverID))
		}
		toolProvider := mcp.NewAgentToolsProvider(mcpGateway, selectors)
		agent := agent.NewAgent(
			a.Identity,
			a.TaskInstructions,
			a.Tags,
			a.Complexity.toModelComplexity(),
		)
		ab := builder.AddAgentNode(a.ID, a.InputMessage.toSchema(), agent, toolProvider)
		agentsByID[a.ID] = ab
	}

	for _, l := range defs.Links {
		fab := agentsByID[l.From]
		tab := agentsByID[l.To]
		if l.TransfersControl != nil && *l.TransfersControl == Yes {
			fab.AddTransferLink(l.ID, l.Name, l.Description, tab)
		} else {
			fab.AddResponseLink(l.ID, l.Name, l.Description, tab, &mesh.ResponseDescription{
				Name:        *l.ResponseName,
				Description: *l.ResponseDescription,
				MessageType: l.ResponseMessageType.toSchema(),
			})
		}
	}

	for _, i := range defs.Inputs {
		tab := agentsByID[i.TargetAgent]
		builder.AddInput(i.ID, i.Name, tab, &mesh.ResponseDescription{
			Name:        i.ResponseName,
			Description: i.ResponseDescription,
			MessageType: i.ResponseMessageType.toSchema(),
		})
	}

	mesh, err := builder.Build(&modelSet{}, mcpGateway, mesh.SimpleDispatcherProvider(nil), nil)
	if err != nil {
		return fmt.Errorf("failed to build mesh: %w", err)
	}

	inputContent, err := json.Marshal(input.Value)
	if err != nil {
		return fmt.Errorf("failed to marshal input value: %w", err)
	}
	inputMessage, err := serializable.ReadJSON(bytes.NewReader(inputContent))
	if err != nil {
		return fmt.Errorf("failed to read input message: %w", err)
	}

	im, ok := inputMessage.(serializable.VMap)
	if !ok {
		return fmt.Errorf("invalid input message: %T", inputMessage)
	}

	requestID, err := mesh.Request(ctx, convo, input.InputName, im)
	if err != nil {
		return fmt.Errorf("failed to make request: %w", err)
	}

	outputs := convo.GetRequestOutputs(ctx, requestID)

	for output, err := range outputs {
		if err != nil {
			return fmt.Errorf("error getting request outputs: %w", err)
		}

		responseBytes, err := serializable.AppendJSON(nil, output.Data)
		if err != nil {
			return fmt.Errorf("failed to append json: %w", err)
		}

		var buf bytes.Buffer
		err = json.Indent(&buf, responseBytes, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to indent json: %w", err)
		}

		fmt.Println(buf.String())
	}

	return nil
}
