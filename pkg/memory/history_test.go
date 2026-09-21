package memory

import (
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mnemonic"
)

func TestRenderHistory(t *testing.T) {
	at := time.Date(2026, 9, 17, 18, 42, 3, 0, time.UTC)
	got := model.RenderConversationHistoryXML(modelConversationTurns([]turn{
		{
			sequence: 12,
			at:       at,
			speaker:  &mnemonic.Speaker{Name: "Ada", Role: mnemonic.SpeakerExternal},
			content:  `{"question":"where is my order"}`,
		},
		{
			sequence: 13,
			at:       at.Add(2 * time.Second),
			speaker:  &mnemonic.Speaker{Name: "support", Role: mnemonic.SpeakerAgent},
			content:  `{"answer":"it shipped on Tuesday"}`,
		},
	}))

	want := `<conversation_history>
What was said in this conversation, oldest first.
<turns_omitted count="11"/>
<turn seq="12" from="user" name="Ada" at="2026-09-17T18:42:03Z">
{"question":"where is my order"}
</turn>
<turn seq="13" from="agent" name="support" at="2026-09-17T18:42:05Z">
{"answer":"it shipped on Tuesday"}
</turn>
</conversation_history>
`
	if got != want {
		t.Errorf("history =\n%s\nwant\n%s", got, want)
	}
}

// A stretch that is not here is stated where it falls, so a history that holds
// the turns answering a request shows the gaps between them as well.
func TestRenderHistoryStatesWhereTheTurnsItLeftOutFall(t *testing.T) {
	// The conversation starts at turn 9, so eight turns come before it.
	got := model.RenderConversationHistoryXML(modelConversationTurns([]turn{{sequence: 9, content: "{}"}}))
	if !strings.Contains(got, `<turns_omitted count="8"/>`) {
		t.Errorf("history does not state the turns before the first one it holds:\n%s", got)
	}

	// A history of what answers a request holds turns from across the
	// conversation, and the stretch between two of them is stated between them.
	got = model.RenderConversationHistoryXML(modelConversationTurns([]turn{
		{sequence: 1, content: "{}"},
		{sequence: 4, content: "{}"},
		{sequence: 5, content: "{}"},
	}))
	if strings.Count(got, "<turns_omitted") != 1 {
		t.Errorf("history states the wrong number of gaps:\n%s", got)
	}
	if !strings.Contains(got, "</turn>\n<turns_omitted count=\"2\"/>\n<turn seq=\"4\"") {
		t.Errorf("the gap is not stated where it falls:\n%s", got)
	}

	// A run with nothing missing shows no gap.
	got = model.RenderConversationHistoryXML(modelConversationTurns([]turn{
		{sequence: 1, content: "{}"},
		{sequence: 2, content: "{}"},
	}))
	if strings.Contains(got, "<turns_omitted") {
		t.Errorf("history states a gap where the turns follow each other:\n%s", got)
	}
}

func TestRenderHistoryStatesAPartialTurn(t *testing.T) {
	got := model.RenderConversationHistoryXML(modelConversationTurns([]turn{{sequence: 1, content: "{}", partial: true}}))
	if !strings.Contains(got, `partial="true"`) {
		t.Errorf("history does not state that a turn is a part of what was said:\n%s", got)
	}
}

func TestRenderHistoryWithoutASpeaker(t *testing.T) {
	got := model.RenderConversationHistoryXML(modelConversationTurns([]turn{{sequence: 1, content: "{}"}}))
	// A turn with no speaker is stated as the participant, and names nobody.
	if !strings.Contains(got, `from="user"`) || strings.Contains(got, "name=") {
		t.Errorf("a turn with no speaker reads wrong:\n%s", got)
	}
}

func TestRenderHistoryQuotesANameThatHoldsAQuote(t *testing.T) {
	got := model.RenderConversationHistoryXML(modelConversationTurns([]turn{{
		sequence: 1,
		speaker:  &mnemonic.Speaker{Name: `Ada "the builder"`, Role: mnemonic.SpeakerExternal},
		content:  "{}",
	}}))
	// The quotes of the name are escaped, so the attribute still ends where it
	// should and the turn is still one element.
	if !strings.Contains(got, `name="Ada \"the builder\""`) {
		t.Errorf("a name holding a quote was not escaped:\n%s", got)
	}
	if strings.Count(got, "<turn") != 1 || strings.Count(got, "</turn>") != 1 {
		t.Errorf("the turn is not one element:\n%s", got)
	}
}

func TestRenderHistoryEndsTheContentOnItsOwnLine(t *testing.T) {
	// Content that already ends in a newline does not gain a second one.
	got := model.RenderConversationHistoryXML(modelConversationTurns([]turn{{sequence: 1, content: "{}\n"}}))
	if strings.Contains(got, "{}\n\n</turn>") {
		t.Errorf("the content gained a second line ending:\n%s", got)
	}
	if !strings.Contains(got, "{}\n</turn>") {
		t.Errorf("the content does not end on its own line:\n%s", got)
	}
}
