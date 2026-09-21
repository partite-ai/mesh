package graph

import (
	"errors"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"

	"github.com/partite-ai/mesh/pkg/graph/model"
)

// A recall result reads back with what each search made of each record, which
// is what says why a record came back or did not.
func TestARecallResultSaysWhatEachSearchFound(t *testing.T) {
	got := memoryRecallResultOf(mnemonic.Recall[mnemonic.Memory]{
		Weighed:      12,
		Budget:       2000,
		Spent:        140,
		Depth:        50,
		TextFound:    3,
		MeaningFound: 0,
		EmbedError:   errors.New("the embedder answered 429"),
		Took:         mnemonic.Timing{Total: 1500 * time.Millisecond, Embed: 400 * time.Millisecond},
		Records: []mnemonic.Scored[mnemonic.Memory]{{
			Record: mnemonic.Memory{
				Ref:   mnemonic.RecordRef{Type: mnemonic.RecordObservation, ID: 7},
				Text:  "Mike does not like hot food.",
				Topic: "what Mike eats",
				Facts: []mnemonic.FactID{1, 2},
				Tags:  []mnemonic.Tag{{Key: "user", Value: "Mike"}},
			},
			Score:  0.42,
			Scores: mnemonic.Scores{Text: 0.08, Meaning: 0.71},
			Tokens: 9,
			Ranks:  mnemonic.Ranks{Text: 2},
		}},
		Dropped: []mnemonic.Scored[mnemonic.Memory]{{
			Record: mnemonic.Memory{
				Ref:  mnemonic.RecordRef{Type: mnemonic.RecordChunk, ID: 9},
				Text: "I had the curry",
			},
			Ranks: mnemonic.Ranks{Text: 3, Recent: 4},
		}},
	})

	if got.Weighed != 12 || got.Spent != 140 || got.TextFound != 3 || got.MeaningFound != 0 {
		t.Errorf("the result reads %+v, want what the recall counted", got)
	}
	if got.EmbedError == nil || *got.EmbedError != "the embedder answered 429" {
		t.Errorf("embedError = %v, want why the query has no vector", got.EmbedError)
	}
	if got.Took.Total != 1500 || got.Took.Embed != 400 {
		t.Errorf("took = %+v, want the milliseconds the recall spent", got.Took)
	}

	if len(got.Records) != 1 {
		t.Fatalf("the result holds %d records, want the one that came back", len(got.Records))
	}
	record := got.Records[0]
	if record.Type != model.MemoryRecordTypeObservation || record.ID != "7" {
		t.Errorf("the record is %s %s, want observation 7", record.Type, record.ID)
	}
	if record.TextScore != 0.08 || record.MeaningScore != 0.71 {
		t.Errorf("the record reads %v by words and %v by meaning, want what each search measured",
			record.TextScore, record.MeaningScore)
	}
	if record.TextRank != 2 || record.MeaningRank != 0 {
		t.Errorf("the record ranks %d by words and %d by meaning, want 2 and none",
			record.TextRank, record.MeaningRank)
	}
	// The count of facts under an observation is what says whether a recall
	// leaves it out for holding one.
	if record.FactCount != 2 {
		t.Errorf("the observation reads %d facts, want the two under it", record.FactCount)
	}
	if record.Topic == nil || *record.Topic != "what Mike eats" {
		t.Errorf("topic = %v, want what the observation is about", record.Topic)
	}

	if len(got.Dropped) != 1 || got.Dropped[0].ID != "9" {
		t.Fatalf("the result holds %d dropped records, want the one the budget left out",
			len(got.Dropped))
	}
	if got.Dropped[0].Recent != 4 {
		t.Errorf("the dropped chunk reads %d turns back, want 4", got.Dropped[0].Recent)
	}
}
