package task

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// doublingCatalog has one component, X, whose property a applies X twice, so
// checking a component nested d levels deep takes about 2^d steps.
const doublingCatalog = `{"components":{"X":{"type":"object","properties":{"component":{"type":"string"},"a":{"allOf":[{"$ref":"#/components/X"},{"$ref":"#/components/X"}]}}}}}`

func TestAComponentThatTakesTooLongToCheckIsRefused(t *testing.T) {
	c, err := parseA2UICatalog([]byte(doublingCatalog))
	if err != nil {
		t.Fatal(err)
	}
	component := map[string]any{"component": "X"}
	for range 40 {
		component = map[string]any{"component": "X", "a": component}
	}
	if err := c.validateComponent(component); err == nil || !strings.Contains(err.Error(), "could not be checked") {
		t.Errorf("got %v, want the component refused as too long to check", err)
	}
}

// The catalog is resolved once, not once for each component.
func TestACatalogOfManyComponentsIsParsedOnce(t *testing.T) {
	components := map[string]any{}
	for i := range 5000 {
		components[fmt.Sprintf("C%d", i)] = map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}}
	}
	raw, err := json.Marshal(map[string]any{"components": components})
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseA2UICatalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.validateComponent(map[string]any{"component": "C4999", "text": "hi"}); err != nil {
		t.Error(err)
	}
	if err := c.validateComponent(map[string]any{"component": "C7", "text": 1.0}); err == nil || !strings.HasPrefix(err.Error(), "at /text:") {
		t.Errorf("got %v, want an error at /text", err)
	}
}

// A schema reached many ways is gathered once, so following an overlay's
// pointer into it does not multiply.
func TestSchemasAtGathersEachSchemaOnce(t *testing.T) {
	defs := map[string]any{"d30": map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}}}
	for i := range 30 {
		next := map[string]any{"$ref": fmt.Sprintf("#/$defs/d%d", i+1)}
		defs[fmt.Sprintf("d%d", i)] = map[string]any{"allOf": []any{next, next}}
	}
	raw, err := json.Marshal(map[string]any{
		"$defs":      defs,
		"components": map[string]any{"X": map[string]any{"type": "object", "properties": map[string]any{"v": map[string]any{"$ref": "#/$defs/d0"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseA2UICatalog(raw)
	if err != nil {
		t.Fatal(err)
	}
	// The property, then d0 to d29 with the two refs of each, then d30, each
	// once.
	if schemas := c.schemasAt("X", []string{"v"}, true); len(schemas) != 92 {
		t.Errorf("gathered %d schemas, want 92", len(schemas))
	}
	if kinds, ok := c.overlayKinds("X", []string{"v", "x"}); !ok || !kinds[kindString] {
		t.Errorf("kinds %v, %v; want a string", kinds, ok)
	}
}
