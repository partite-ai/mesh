package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

// A schema hashes the same whatever order its keys arrive in, and the same as
// it did when definitions held the schema as a map: a relay that sends the
// server's order and one that sends sorted keys stay interchangeable, and calls
// queued against an existing hash still route.
func TestHashIgnoresTheOrderOfSchemaKeys(t *testing.T) {
	ordered := &ToolDefinition{Name: "search", InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"},"limit":{"type":"integer"}},"required":["q"]}`)}
	sorted := &ToolDefinition{Name: "search", InputSchema: json.RawMessage(`{"properties":{"limit":{"type":"integer"},"q":{"type":"string"}},"required":["q"],"type":"object"}`)}
	if ordered.Hash() != sorted.Hash() {
		t.Fatalf("the same schema in two orders hashed %s and %s", ordered.Hash(), sorted.Hash())
	}

	// What Hash computed when the schema was a map[string]any.
	var schema map[string]any
	json.Unmarshal(ordered.InputSchema, &schema)
	asMap, _ := json.Marshal(struct {
		Name        string         `json:"name"`
		InputSchema map[string]any `json:"inputSchema"`
	}{"search", schema})
	if got, want := ordered.Hash(), hashOf(asMap); got != want {
		t.Errorf("hash is %s; want %s, as before", got, want)
	}
}

func TestToolDefinitionKeepsTheSchemaAsSent(t *testing.T) {
	const schema = `{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"number"}}}`
	tool, err := decodeTool(json.RawMessage(`{"name":"t","inputSchema":` + schema + `}`))
	if err != nil {
		t.Fatal(err)
	}
	definition, err := toolDefinitionFromMCP(tool)
	if err != nil {
		t.Fatal(err)
	}
	if string(definition.InputSchema) != schema {
		t.Errorf("input schema is %s; want %s", definition.InputSchema, schema)
	}
	if definition.OutputSchema != nil {
		t.Errorf("output schema is %s; want none", definition.OutputSchema)
	}
}

// hashOf hashes a payload the way Hash does.
func hashOf(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:16])
}
