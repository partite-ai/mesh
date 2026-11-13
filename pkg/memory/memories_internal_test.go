package memory

import (
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mnemonic"
)

// A record of each kind is written under a name that says what it is, with the
// dates and the speaker it holds and nothing else.
func TestEachKindOfRecordIsWrittenAsWhatItIs(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 9, d, 14, 30, 0, 0, time.UTC) }

	for _, tc := range []struct {
		name   string
		memory mnemonic.Memory
		want   string
	}{
		{
			name: "an observation is a summary of one topic",
			memory: mnemonic.Memory{
				Ref:    mnemonic.RecordRef{Type: mnemonic.RecordObservation, ID: 7},
				Text:   "Ada runs the LP-400 near its duty limit.",
				Topic:  "label printers",
				At:     day(14),
				Period: mnemonic.TimeRange{Start: day(1), End: day(30)},
			},
			want: `<summary about="label printers" on="2026-09-14" from="2026-09-01" until="2026-09-30">
Ada runs the LP-400 near its duty limit.
</summary>
`,
		},
		{
			name: "a fact is one claim on one day",
			memory: mnemonic.Memory{
				Ref:   mnemonic.RecordRef{Type: mnemonic.RecordFact, ID: 42},
				Text:  "Ada ordered 500 thermal rolls.",
				Class: mnemonic.ClassWorld,
				At:    day(11),
			},
			want: `<fact on="2026-09-11">
Ada ordered 500 thermal rolls.
</fact>
`,
		},
		{
			name: "a chunk is a quote, and it states who said it",
			memory: mnemonic.Memory{
				Ref:     mnemonic.RecordRef{Type: mnemonic.RecordChunk, ID: 3},
				Text:    "the printer jams every few labels",
				At:      day(14),
				Speaker: &mnemonic.Speaker{Name: "Ada", Role: mnemonic.SpeakerExternal},
			},
			want: `<quote said_by="Ada" on="2026-09-14">
the printer jams every few labels
</quote>
`,
		},
		{
			name: "a quote of nobody in particular states no speaker",
			memory: mnemonic.Memory{
				Ref:  mnemonic.RecordRef{Type: mnemonic.RecordChunk, ID: 4},
				Text: "The LP-400 is rated for 5000 labels a day.",
				At:   day(2),
			},
			want: `<quote on="2026-09-02">
The LP-400 is rated for 5000 labels a day.
</quote>
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := renderToolReplyRecords([]mnemonic.Scored[mnemonic.Memory]{{Record: tc.memory}}, false)
			if got != tc.want {
				t.Errorf("the record is written as\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// The description of an injection is what the memories element says these
// records are. Without one, only the records are written.
func TestTheDescriptionOfAnInjectionHeadsTheSection(t *testing.T) {
	records := []mnemonic.Scored[mnemonic.Memory]{{Record: mnemonic.Memory{
		Ref:  mnemonic.RecordRef{Type: mnemonic.RecordFact, ID: 1},
		Text: "Ada ordered 500 thermal rolls.",
	}}}

	const description = "What this customer has told us before. It can be out of date."
	got := model.RenderMemoriesXML(description, modelMemoryRecords(records, false))
	want := "<memories>\n" + description + "\n<fact>\nAda ordered 500 thermal rolls.\n</fact>\n</memories>\n"
	if got != want {
		t.Errorf("the element is\n%s\nwant\n%s", got, want)
	}

	got = model.RenderMemoriesXML("", modelMemoryRecords(records, false))
	want = "<memories>\n<fact>\nAda ordered 500 thermal rolls.\n</fact>\n</memories>\n"
	if got != want {
		t.Errorf("an injection with no description wrote\n%s", got)
	}
}

// An identity round trips, so a tool can be pointed back at what an agent was
// shown.
func TestARecordIdentityNamesItsRecord(t *testing.T) {
	for _, want := range []mnemonic.RecordRef{
		{Type: mnemonic.RecordChunk, ID: 1},
		{Type: mnemonic.RecordFact, ID: 42},
		{Type: mnemonic.RecordObservation, ID: 9007199254740993},
	} {
		got, err := parseRecordIdentity(recordIdentity(want))
		if err != nil {
			t.Fatalf("parseRecordIdentity(%q) = %v", recordIdentity(want), err)
		}
		if got != want {
			t.Errorf("the identity %q reads back as %+v, want %+v", recordIdentity(want), got, want)
		}
	}

	for _, bad := range []string{"", "chunk", "chunk-", "-1", "turn-1", "chunk-one"} {
		if _, err := parseRecordIdentity(bad); err == nil {
			t.Errorf("parseRecordIdentity(%q) did not return an error", bad)
		}
	}
}

// What a tool reads around a record is written the way an injection writes it,
// so an agent reads one format whether memory was put in its prompt or it
// called a tool to read it.
func TestWhatAnExpansionReadsIsWrittenLikeAnInjection(t *testing.T) {
	day := time.Date(2026, 9, 14, 14, 30, 0, 0, time.UTC)

	got := renderToolReplyChunks([]mnemonic.Chunk{{
		ID:       3,
		Text:     "the printer jams every few labels",
		Time:     day,
		Sequence: 2,
		Speaker:  &mnemonic.Speaker{Name: "Ada", Role: mnemonic.SpeakerExternal},
	}}, true)
	want := "<quote id=\"chunk-3\" said_by=\"Ada\" on=\"2026-09-14\">\n" +
		"the printer jams every few labels\n</quote>\n"
	if got != want {
		t.Errorf("a quote read around a record is written as\n%s\nwant\n%s", got, want)
	}

	var sb strings.Builder
	model.WriteMemoryXML(&sb, modelMemoryRecord(memoryOfFact(mnemonic.Fact{
		ID:         42,
		Text:       "Ada ordered 500 thermal rolls.",
		Class:      mnemonic.ClassWorld,
		ObservedAt: day,
	}), true))
	want = "<fact id=\"fact-42\" on=\"2026-09-14\">\nAda ordered 500 thermal rolls.\n</fact>\n"
	if sb.String() != want {
		t.Errorf("a fact under a summary is written as\n%s\nwant\n%s", sb.String(), want)
	}
}
