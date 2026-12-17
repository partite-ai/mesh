package grounding

import (
	"context"
	"errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type failingResourcesConvo struct {
	conversation.Conversation
	called bool
}

func (c *failingResourcesConvo) ResourcesByHandle(context.Context, ...string) ([]resource.Handle, error) {
	c.called = true
	return nil, errors.New("ResourcesByHandle should not be called")
}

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

func TestValidateCitationsSkipsHistoryWhenGroundingDisabledOrUncited(t *testing.T) {
	history := []model.MessagePart{
		model.NewToolOutputPart("call_read", []serializable.Value{resource.Reference("r2")}, false),
	}

	disabledConvo := &failingResourcesConvo{}
	disabledType := &serializable.TMap{Properties: serializable.TProperties{{
		Name: "answer",
		Type: &serializable.TString{},
	}}}
	if _, err := ValidateCitations(context.Background(), disabledConvo, history, answerInput("plain"), disabledType); err != nil {
		t.Fatalf("disabled grounding failed: %v", err)
	}
	if disabledConvo.called {
		t.Fatal("ResourcesByHandle was called even though grounding is disabled")
	}

	enabledNoCitationsConvo := &failingResourcesConvo{}
	enabledType := answerType(serializable.GroundingConfiguration{Enabled: true, ValidateText: true})
	if _, err := ValidateCitations(context.Background(), enabledNoCitationsConvo, history, answerInput("plain"), enabledType); err != nil {
		t.Fatalf("uncited grounded field failed: %v", err)
	}
	if enabledNoCitationsConvo.called {
		t.Fatal("ResourcesByHandle was called even though no citations were emitted")
	}
}
