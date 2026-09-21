package graph

import (
	"github.com/partite-ai/mesh/pkg/memory"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/graph/model"
)

// A history that keeps the newest turns searches for nothing, so it has no
// query and reads back with none. It is what a profile that gives only a
// budget holds, and reading a query out of it would read a source of no kind.
func TestAHistoryThatKeepsTheNewestTurnsReadsBackWithNoQuery(t *testing.T) {
	for _, held := range []struct {
		name    string
		history *memory.ConversationHistoryInjection
	}{
		{
			name:    "a history that states only a budget",
			history: &memory.ConversationHistoryInjection{TokenBudget: 4000},
		},
		{
			name: "a history that states the newest turns",
			history: &memory.ConversationHistoryInjection{
				TokenBudget: 4000,
				Selection:   memory.HistorySelectionKindRecent,
			},
		},
	} {
		t.Run(held.name, func(t *testing.T) {
			got, err := apiMemoryConversationHistory(held.history)
			if err != nil {
				t.Fatalf("apiMemoryConversationHistory() = %v", err)
			}
			if got.Selection != model.MemoryHistorySelectionKindRecent {
				t.Errorf("the history reads back as %v, want the newest turns", got.Selection)
			}
			if got.Query != nil {
				t.Errorf("the history reads back with the query %+v, want none", got.Query)
			}
			if got.TokenBudget != 4000 {
				t.Errorf("the history reads back with a budget of %d, want 4000", got.TokenBudget)
			}
		})
	}
}

// A history that keeps the turns that answer the request reads back with the
// query it searches for.
func TestAHistoryThatKeepsTheRelevantTurnsReadsBackWithItsQuery(t *testing.T) {
	got, err := apiMemoryConversationHistory(&memory.ConversationHistoryInjection{
		TokenBudget: 4000,
		Selection:   memory.HistorySelectionKindRelevant,
		Query: memory.QuerySource{
			Kind: memory.QuerySourceKindFixed,
			Text: "label printer",
		},
	})
	if err != nil {
		t.Fatalf("apiMemoryConversationHistory() = %v", err)
	}
	if got.Selection != model.MemoryHistorySelectionKindRelevant {
		t.Errorf("the history reads back as %v, want the turns that answer the request", got.Selection)
	}
	if got.Query == nil || got.Query.Kind != model.MemoryQuerySourceKindFixed {
		t.Fatalf("the history reads back with the query %+v, want the fixed one it holds", got.Query)
	}
	if got.Query.Text == nil || *got.Query.Text != "label printer" {
		t.Errorf("the query reads back as %v, want the text it holds", got.Query.Text)
	}
}

// What a caller writes reads back as what they wrote, for each selection.
func TestAHistoryRoundTripsThroughTheAPI(t *testing.T) {
	for _, held := range []struct {
		name string
		in   *model.MemoryConversationHistoryInput
	}{
		{
			name: "the newest turns",
			in: &model.MemoryConversationHistoryInput{
				TokenBudget: 2000,
				Selection:   model.MemoryHistorySelectionKindRecent,
			},
		},
		{
			name: "the turns that answer the request",
			in: &model.MemoryConversationHistoryInput{
				TokenBudget: 2000,
				Selection:   model.MemoryHistorySelectionKindRelevant,
				Query: graphql.OmittableOf(&model.MemoryQuerySourceInput{
					Kind: model.MemoryQuerySourceKindDerived,
				}),
			},
		},
	} {
		t.Run(held.name, func(t *testing.T) {
			stored, err := memoryConversationHistoryOf(graphql.OmittableOf(held.in))
			if err != nil {
				t.Fatalf("memoryConversationHistoryOf() = %v", err)
			}
			got, err := apiMemoryConversationHistory(stored)
			if err != nil {
				t.Fatalf("apiMemoryConversationHistory() = %v", err)
			}
			if got.Selection != held.in.Selection || got.TokenBudget != held.in.TokenBudget {
				t.Errorf("the history read back as %+v, want what was written", got)
			}
			if wrote := held.in.Query.IsSet(); wrote != (got.Query != nil) {
				t.Errorf("the history read back with a query of %+v, want one only where it was written",
					got.Query)
			}
		})
	}
}

// A history that keeps the turns answering the request has no query, which
// is a profile that cannot be written.
func TestAHistoryOfRelevantTurnsNeedsAQuery(t *testing.T) {
	_, err := memoryConversationHistoryOf(graphql.OmittableOf(&model.MemoryConversationHistoryInput{
		TokenBudget: 2000,
		Selection:   model.MemoryHistorySelectionKindRelevant,
	}))
	if err == nil {
		t.Error("a history of the turns that answer the request was written with no query")
	}
}
