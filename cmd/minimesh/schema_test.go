package main

import (
	"encoding/json"
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

// The example mesh file passes, and an agent that breaks agent.json fails,
// which only happens if mesh.json's reference to agent.json is followed.
func TestTheMeshFileSchemaFollowsItsReferences(t *testing.T) {
	schema, err := meshFileSchema()
	if err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile("mesh.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var example map[string]any
	if err := yaml.Unmarshal(raw, &example); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(example)
	if err != nil {
		t.Fatal(err)
	}
	var exampleJSON any
	if err := json.Unmarshal(encoded, &exampleJSON); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(exampleJSON); err != nil {
		t.Errorf("the example mesh file failed: %v", err)
	}

	var broken any
	if err := json.Unmarshal([]byte(`{"agents":[{"id":5}]}`), &broken); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(broken); err == nil {
		t.Error("an agent with a numeric id passed")
	}
}
