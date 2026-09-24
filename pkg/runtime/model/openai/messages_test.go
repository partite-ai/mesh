package openai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/openai/openai-go/responses"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// A stored part must replay to the API as the JSON the API returned, with no
// fields from other union variants.
func TestOpenAIPartSerdeRoundTrip(t *testing.T) {
	raw := `{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"hi","annotations":[]}]}`
	var part responses.ResponseOutputItemUnion
	if err := json.Unmarshal([]byte(raw), &part); err != nil {
		t.Fatal(err)
	}
	serde := openaiPartSerde[modelResponseText, *modelResponseText]{}

	stored, err := serde.Encode(modelResponseText{part: part})
	if err != nil {
		t.Fatal(err)
	}
	if string(stored.(serializable.VString)) != raw {
		t.Fatalf("stored form changed: %s", stored)
	}

	decoded, err := serde.Decode(stored)
	if err != nil {
		t.Fatal(err)
	}
	p := decoded.getOpenAIPart().AsMessage().ToParam()
	sent, err := json.Marshal(responses.ResponseInputItemUnionParam{OfOutputMessage: &p})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"queries"`, `"results"`, `"arguments"`, `"call_id"`, `"action"`} {
		if strings.Contains(string(sent), field) {
			t.Fatalf("replayed item carries %s: %s", field, sent)
		}
	}
	if decoded.GetText() != "hi" {
		t.Fatalf("text lost: %q", decoded.GetText())
	}
}
