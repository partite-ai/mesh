package grounding

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A map that takes additional properties may hold keys its type does not
// declare. They ask for no citations, and pass through unchanged.
func TestAnUndeclaredPropertyPassesThrough(t *testing.T) {
	typ := &serializable.TMap{AdditionalProperties: optional.Of(true)}
	input := serializable.NewMap(
		serializable.ObjectProperty{Key: "said", Value: serializable.VString("hi")},
	)
	out, err := ValidateCitations(context.Background(), nil, nil, input, typ)
	if err != nil {
		t.Fatalf("ValidateCitations: %v", err)
	}
	said, _ := serializable.GetMapValue[string](out, "said")
	if said != "hi" {
		t.Errorf("said = %q, want hi", said)
	}
}
