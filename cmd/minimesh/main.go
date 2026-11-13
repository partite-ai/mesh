package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"time"

	"github.com/partite-ai/jsonschema-go/jsonschema"
	"gopkg.in/yaml.v3"

	"github.com/partite-ai/mesh/pkg/asset/memstore"
	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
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

	schema, err := meshFileSchema()
	if err != nil {
		return err
	}
	// The JSON form is what the mesh file is read as, so it is what is checked.
	var meshFileJSON any
	if err := json.Unmarshal(jsonContent, &meshFileJSON); err != nil {
		return fmt.Errorf("failed to read mesh file as JSON: %w", err)
	}
	if err := schema.Validate(meshFileJSON); err != nil {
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
		id:       "1",
		requests: make(map[conversation.RequestID]chan conversation.RequestOutput),
		ended:    make(map[conversation.RequestID]bool),
	}
	convoStore.conversations[convo.id] = convo

	mcpServers := make(map[string]any)
	for id, server := range defs.McpServers {
		mcpServers[id] = server.Server
	}
	mcpConnStore := &mcpConnectionStore{
		mcpServers: mcpServers,
	}
	// The assets of images and embedded resources are kept in memory, with
	// the conversations that hold them.
	mcpGateway := mcp.NewGateway(mcpConnStore, mcp.NewConnectionPool(5*time.Minute), memstore.New())

	var builder mesh.Builder

	// minimesh has no boundaries, and a scope with none allows everything.
	scope := &boundary.ConversationScope{}

	agentsByID := make(map[string]*mesh.AgentNodeBuilder)
	for _, a := range defs.Agents {
		selectors := make([]mcp.ConnectionToolSelector, 0, len(a.McpServers))
		for _, serverID := range a.McpServers {
			selectors = append(selectors, mcp.ConnectionIDConnectionToolSelector(serverID))
		}
		toolProvider := scope.ContextProvider(nil, mcp.NewAgentToolsProvider(mcpGateway, selectors, nil))
		ab := builder.AddAgentNode(a.ID, a.InputMessage.toSchema(), a.Identity, a.TaskInstructions, a.Tags, a.Complexity.toModelComplexity(), toolProvider)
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

	dispatcher := inmemory.NewDispatcher()
	built, err := builder.Build(&modelSet{}, mcpGateway, inmemory.NewCheckpointer(), dispatcher, nil, 0, 0, 0)
	if err != nil {
		return fmt.Errorf("failed to build mesh: %w", err)
	}
	runner := inmemory.NewRunner(dispatcher, func(ctx context.Context, conversationID string) (conversation.Conversation, *mesh.Mesh, error) {
		c, err := convoStore.Get(ctx, conversationID)
		return c, built, err
	})
	go runner.Run(ctx)

	inputContent, err := json.Marshal(input.Value)
	if err != nil {
		return fmt.Errorf("failed to marshal input value: %w", err)
	}
	inputMessage, err := serializable.ReadRawJSON(bytes.NewReader(inputContent))
	if err != nil {
		return fmt.Errorf("failed to read input message: %w", err)
	}

	im, ok := inputMessage.(serializable.VMap)
	if !ok {
		return fmt.Errorf("invalid input message: %T", inputMessage)
	}

	requestID, err := built.Request(ctx, convo, input.InputName, im)
	if err != nil {
		return fmt.Errorf("failed to make request: %w", err)
	}

	outputs := convo.GetRequestOutputs(ctx, requestID)

	for output, err := range outputs {
		if err != nil {
			return fmt.Errorf("error getting request outputs: %w", err)
		}

		responseBytes, err := serializable.AppendRawJSON(nil, output.Data)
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

// schemaBaseURI is where the embedded schemas say they live. They refer to
// each other relative to it.
const schemaBaseURI = "https://partite.ai/minimesh/schema/"

// meshFileSchema reads the embedded schemas and resolves the one for a mesh
// file, loading the others it refers to from the same files.
func meshFileSchema() (*jsonschema.Resolved, error) {
	entries, err := schemaFS.ReadDir("schema")
	if err != nil {
		return nil, fmt.Errorf("failed to read schema directory: %w", err)
	}
	schemas := make(map[string]*jsonschema.Schema, len(entries))
	for _, entry := range entries {
		raw, err := schemaFS.ReadFile("schema/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("failed to read schema file %s: %w", entry.Name(), err)
		}
		var schema jsonschema.Schema
		if err := json.Unmarshal(raw, &schema); err != nil {
			return nil, fmt.Errorf("failed to decode schema file %s: %w", entry.Name(), err)
		}
		schemas[schemaBaseURI+entry.Name()] = &schema
	}
	root, ok := schemas[schemaBaseURI+"mesh.json"]
	if !ok {
		return nil, errors.New("no schema for a mesh file")
	}
	resolved, err := root.Resolve(&jsonschema.ResolveOptions{
		BaseURI: schemaBaseURI + "mesh.json",
		Loader: func(uri *url.URL) (*jsonschema.Schema, error) {
			if schema, ok := schemas[uri.String()]; ok {
				return schema, nil
			}
			return nil, fmt.Errorf("no embedded schema %s", uri)
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to compile schema: %w", err)
	}
	return resolved, nil
}
