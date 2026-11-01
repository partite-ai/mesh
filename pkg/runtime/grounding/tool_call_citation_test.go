package grounding

import (
	"context"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A citation of a tool call holds if it holds of any value of the call's
// output, since the model is shown each in a tag of its own. A json_pointer
// is tried against each value.
func TestACitationOfAToolCallHoldsOfAnyValue(t *testing.T) {
	sources := []*source{{toolCallID: "call_1", data: []serializable.Value{
		serializable.VString("Found two files."),
		serializable.NewMap(serializable.ObjectProperty{Key: "owner", Value: serializable.VString("Ada")}),
		serializable.VString("Both are new."),
	}}}
	for _, test := range []struct {
		name     string
		citation citation
		holds    bool
	}{
		{"text of the last value", citation{toolCallID: "call_1", content: "Both are new", validateText: true}, true},
		{"a field of the second value", citation{toolCallID: "call_1", jsonPointer: "/owner", content: "Ada", validateText: true}, true},
		{"text of no value", citation{toolCallID: "call_1", content: "Three files", validateText: true}, false},
		{"a field no value has", citation{toolCallID: "call_1", jsonPointer: "/size", content: "3", validateText: true}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := validateToolCallCitation(&test.citation, sources); (err == nil) != test.holds {
				t.Errorf("holds = %v (%v), want %v", err == nil, err, test.holds)
			}
		})
	}
}

// resourcesConversation is a conversation that has resources and nothing else.
type resourcesConversation struct {
	conversation.Conversation
	handles []resource.Handle
}

func (c resourcesConversation) Resources(context.Context) ([]resource.Handle, error) {
	return c.handles, nil
}

func (c resourcesConversation) ResourcesByHandle(_ context.Context, handles ...string) ([]resource.Handle, error) {
	return resource.FindAll(c.handles, handles...), nil
}

func (c resourcesConversation) HasResources(context.Context) (bool, error) {
	return len(c.handles) > 0, nil
}

// What read_resource read is cited as the read_resource call, checked against
// the text of its read result.
func TestAReadIsCitedAsItsCall(t *testing.T) {
	read := resource.NewReadResult(assettest.New("a1", "text/plain", []byte("The gate code is 4417.")), "r1", time.Now(), optional.Uninitialized[int](), optional.Uninitialized[int]())
	convo := resourcesConversation{handles: []resource.Handle{resource.NewHandle("r2", read)}}
	history := []model.MessagePart{model.NewToolOutputPart("call_2", []serializable.Value{resource.Reference("r2")}, false)}

	var se sourceExtractor
	for _, part := range history {
		part.EncodeMessagePart(&se)
	}
	if err := readResultTexts(context.Background(), convo, se.sources); err != nil {
		t.Fatal(err)
	}
	cited := citation{toolCallID: "call_2", content: "The gate code is 4417", validateText: true}
	if err := validateToolCallCitation(&cited, se.sources); err != nil {
		t.Errorf("citing the read: %v", err)
	}
	// The history keeps its own output.
	var original toolOutputValues
	history[0].EncodeMessagePart(&original)
	if _, ok := original.values[0].(serializable.VReference); !ok {
		t.Errorf("the history's output became %T, want it left a reference", original.values[0])
	}
}

type toolOutputValues struct {
	model.NullMessagePartEncoder
	values []serializable.Value
}

func (e *toolOutputValues) EncodeToolOutput(_ string, output []serializable.Value, _ bool) {
	e.values = output
}
