package grounding

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// citedHistory is a conversation's history with one of each source a citation
// can name: a tool call that returned text and JSON, an error, a text chunk,
// resources the input referred to, and a read.
func citedHistory() ([]model.MessagePart, resourcesConversation) {
	meta := serializable.NewMap(serializable.ObjectProperty{Key: "owner", Value: serializable.VString("Ada Lovelace")})
	handles := []resource.Handle{
		resource.NewHandle("r1", resource.NewEmbedded(assettest.New("a1", "text/plain", []byte("The vault holds 10000 coins.")), "conn", "doc://vault", "vault.txt", meta, optional.Uninitialized[time.Time](), false)),
		resource.NewHandle("r2", resource.NewReadResult(assettest.New("a2", "text/plain", []byte("The gate code is 4417.")), "r1", time.Now(), optional.Uninitialized[int](), optional.Uninitialized[int]())),
	}
	history := []model.MessagePart{
		model.NewUserMessagePart(serializable.NewMap(
			serializable.ObjectProperty{Key: "text", Value: serializable.VString("Tell me about the vault.")},
			serializable.ObjectProperty{Key: "file", Value: resource.Reference("r1")},
		)),
		model.NewToolOutputPart("call_1", []serializable.Value{
			serializable.VString("The vault is in Zurich."),
			serializable.NewMap(
				serializable.ObjectProperty{Key: "coins", Value: serializable.VInt(10000)},
				serializable.ObjectProperty{Key: "open", Value: serializable.VBool(true)},
				serializable.ObjectProperty{Key: "balance", Value: serializable.VInt(-5)},
				serializable.ObjectProperty{Key: "rate", Value: serializable.VFloat(-2.5)},
			),
		}, false),
		model.NewToolOutputPart("call_2", []serializable.Value{serializable.VString("The vault is in Oslo.")}, true),
		model.NewToolOutputPart("call_3", []serializable.Value{serializable.NewMap(
			serializable.ObjectProperty{Key: "text_chunk_id", Value: serializable.VString("chunk_1")},
			serializable.ObjectProperty{Key: "content", Value: serializable.VString("Guards change at midnight.")},
		)}, false),
		model.NewToolOutputPart("call_4", []serializable.Value{resource.Reference("r2")}, false),
	}
	return history, resourcesConversation{handles: handles}
}

// answerType is a response with one string field, answer, grounded by config.
func answerType(config serializable.GroundingConfiguration) serializable.Type {
	return &serializable.TMap{Properties: serializable.TProperties{{
		Name:                   "answer",
		Type:                   &serializable.TString{},
		GroundingConfiguration: &config,
	}}}
}

func answerInput(text string) serializable.Value {
	return serializable.NewMap(serializable.ObjectProperty{Key: "answer", Value: serializable.VString(text)})
}

func TestValidateCitations(t *testing.T) {
	checked := serializable.GroundingConfiguration{Enabled: true, ValidateText: true}
	unchecked := serializable.GroundingConfiguration{Enabled: true}
	tests := []struct {
		name   string
		config serializable.GroundingConfiguration
		answer string
		// refused is a part of the error, or empty when the answer is taken.
		refused string
		// output is the answer as it is taken.
		output string
	}{
		{"a tool call's text", checked, `It is in <citation tool_call_id="call_1">Zurich</citation>.`, "", "It is in Zurich."},
		{"a field of a tool call's JSON", checked, `It holds <citation tool_call_id="call_1" json_pointer="/coins">10000</citation> coins.`, "", "It holds 10000 coins."},
		{"a number formatted for display", checked, `It holds <citation tool_call_id="call_1" json_pointer="/coins">$10,000.00</citation>.`, "", "It holds $10,000.00."},
		{"a negative number", checked, `It owes <citation tool_call_id="call_1" json_pointer="/balance">-5</citation>.`, "", "It owes -5."},
		{"a negative fraction", checked, `It falls <citation tool_call_id="call_1" json_pointer="/rate">-2.5</citation>.`, "", "It falls -2.5."},
		{"a boolean", checked, `Open: <citation tool_call_id="call_1" json_pointer="/open">yes</citation>.`, "", "Open: yes."},
		{"a resource the input referred to", checked, `See <citation resource="r1">the vault file</citation>.`, "", "See the vault file."},
		{"a field of a resource's metadata", checked, `Owned by <citation resource="r1" json_pointer="/owner">Ada Lovelace</citation>.`, "", "Owned by Ada Lovelace."},
		{"a text chunk", checked, `<citation text_chunk="chunk_1">Guards change at midnight</citation>.`, "", "Guards change at midnight."},
		{"what read_resource read", checked, `The code is <citation tool_call_id="call_4">4417</citation>.`, "", "The code is 4417."},
		{"text not checked", unchecked, `It is in <citation tool_call_id="call_1">Paris</citation>.`, "", "It is in Paris."},
		{"tags kept when the field preserves them", serializable.GroundingConfiguration{Enabled: true, PreserveCitations: true}, `It is in <citation tool_call_id="call_1">Zurich</citation>.`, "", `It is in <citation tool_call_id="call_1">Zurich</citation>.`},

		{"a tool call that never happened", checked, `<citation tool_call_id="call_9">Zurich</citation>`, "tool call not found: call_9", ""},
		{"a tool call's error", checked, `<citation tool_call_id="call_2">Oslo</citation>`, "tool call not found: call_2", ""},
		{"text the tool call didn't return", checked, `<citation tool_call_id="call_1">Paris</citation>`, "expected an exact substring", ""},
		{"a wrong number", checked, `<citation tool_call_id="call_1" json_pointer="/coins">9000</citation>`, "expected", ""},
		{"a fraction of a whole number", checked, `<citation tool_call_id="call_1" json_pointer="/balance">-5.9</citation>`, "expected", ""},
		{"a negative number without its sign", checked, `<citation tool_call_id="call_1" json_pointer="/balance">5</citation>`, "expected", ""},
		{"a JSON object without a pointer", checked, `<citation tool_call_id="call_3">midnight</citation>`, "citing a map is not supported", ""},
		{"a field the JSON doesn't have", checked, `<citation tool_call_id="call_1" json_pointer="/city">Zurich</citation>`, "failed to evaluate pointer", ""},
		{"a resource the input didn't refer to", checked, `<citation resource="r7">a file</citation>`, "resource not found: r7", ""},
		{"a field the metadata doesn't have", checked, `<citation resource="r1" json_pointer="/size">3</citation>`, "failed to evaluate pointer", ""},
		{"a text chunk that doesn't exist", checked, `<citation text_chunk="chunk_9">Guards change at midnight</citation>`, "chunk not found: chunk_9", ""},
		{"an empty citation of text", checked, `It is in Paris<citation tool_call_id="call_1"></citation>.`, "holds no text", ""},
		{"a citation of text that is only punctuation", checked, `It is in Paris<citation tool_call_id="call_1"> . </citation>.`, "holds no text", ""},
		{"an empty citation of a text chunk", checked, `Paris<citation text_chunk="chunk_1"></citation>.`, "holds no text", ""},
		{"text the chunk doesn't hold", checked, `<citation text_chunk="chunk_1">Guards sleep</citation>`, "expected an exact substring", ""},
		{"a citation that names no source", checked, `<citation>Zurich</citation>`, "names no source", ""},
		{"too few citations", serializable.GroundingConfiguration{Enabled: true, MinimumCitationCount: 2}, `It is in <citation tool_call_id="call_1">Zurich</citation>.`, "expected at least 2 citations in field answer, got 1", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			history, convo := citedHistory()
			out, err := ValidateCitations(context.Background(), convo, history, answerInput(test.answer), answerType(test.config))
			if test.refused != "" {
				if err == nil || !strings.Contains(err.Error(), test.refused) {
					t.Fatalf("error = %v, want one that holds %q", err, test.refused)
				}
				return
			}
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			if got, _ := serializable.GetMapValue[string](out, "answer"); got != test.output {
				t.Errorf("answer = %q, want %q", got, test.output)
			}
		})
	}
}

// Citations in the strings of a list of objects count toward the field of the
// object they are in.
func TestCitationsInAListCountPerElement(t *testing.T) {
	factType := &serializable.TMap{Properties: serializable.TProperties{{
		Name:                   "facts",
		GroundingConfiguration: &serializable.GroundingConfiguration{Enabled: true, ValidateText: true},
		Type: &serializable.TList{Items: &serializable.TMap{Properties: serializable.TProperties{{
			Name:                   "text",
			Type:                   &serializable.TString{},
			GroundingConfiguration: &serializable.GroundingConfiguration{Enabled: true, ValidateText: true, MinimumCitationCount: 1},
		}}}},
	}}}
	fact := func(text string) serializable.Value {
		return serializable.NewMap(serializable.ObjectProperty{Key: "text", Value: serializable.VString(text)})
	}
	history, convo := citedHistory()

	input := serializable.NewMap(serializable.ObjectProperty{Key: "facts", Value: serializable.NewList(
		fact(`In <citation tool_call_id="call_1">Zurich</citation>.`),
		fact(`Code <citation tool_call_id="call_4">4417</citation>.`),
	)})
	if _, err := ValidateCitations(context.Background(), convo, history, input, factType); err != nil {
		t.Errorf("two cited facts: %v", err)
	}

	input = serializable.NewMap(serializable.ObjectProperty{Key: "facts", Value: serializable.NewList(
		fact(`In <citation tool_call_id="call_1">Zurich</citation>.`),
		fact("Code 4417."),
	)})
	if _, err := ValidateCitations(context.Background(), convo, history, input, factType); err == nil || !strings.Contains(err.Error(), "expected at least 1 citations in field text, got 0") {
		t.Errorf("a fact with no citation: %v, want it refused", err)
	}
}
