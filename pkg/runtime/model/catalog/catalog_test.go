package catalog

import (
	"reflect"
	"slices"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

const openAI = model.ProviderTypeOpenAI

// Dimensions is the marker in these tests: each row sets a different value,
// so the result names the row that won.

func TestAnExactRowWinsOverAPrefixRowAndAPrefixRowOverTheDefaultRow(t *testing.T) {
	table := Table{Overrides: []Entry{
		{Provider: openAI, ID: "gpt-5", Dimensions: 3},
		{Provider: openAI, Prefix: true, ID: "", Dimensions: 1},
		{Provider: openAI, Prefix: true, ID: "gpt-", Dimensions: 2},
	}}
	for id, want := range map[string]int{"gpt-5": 3, "gpt-4.1": 2, "o3": 1} {
		if got := table.Lookup(openAI, id).Dimensions; got != want {
			t.Errorf("%s: dimensions %d, want %d", id, got, want)
		}
	}
}

func TestALongerPrefixWinsOverAShorterOne(t *testing.T) {
	table := Table{Overrides: []Entry{
		{Provider: openAI, Prefix: true, ID: "gpt-5", Dimensions: 2},
		{Provider: openAI, Prefix: true, ID: "gpt-", Dimensions: 1},
	}}
	if got := table.Lookup(openAI, "gpt-5-mini").Dimensions; got != 2 {
		t.Fatalf("dimensions %d, want the longer prefix's 2", got)
	}
}

func TestAnOverrideWinsOverAGeneratedRowOfTheSameSpecificity(t *testing.T) {
	table := Table{
		Generated: []Entry{{Provider: openAI, ID: "gpt-5", Dimensions: 1}},
		Overrides: []Entry{{Provider: openAI, ID: "gpt-5", Dimensions: 2}},
	}
	if got := table.Lookup(openAI, "gpt-5").Dimensions; got != 2 {
		t.Fatalf("dimensions %d, want the override's 2", got)
	}
}

func TestAnOverridePrefixRowDoesNotWinOverAGeneratedExactRow(t *testing.T) {
	table := Table{
		Generated: []Entry{{Provider: openAI, ID: "gpt-5", Dimensions: 1}},
		Overrides: []Entry{{Provider: openAI, Prefix: true, ID: "gpt-", Dimensions: 2}},
	}
	if got := table.Lookup(openAI, "gpt-5").Dimensions; got != 1 {
		t.Fatalf("dimensions %d, want the exact row's 1", got)
	}
}

func TestTwoRowsOfEqualSpecificityApplyInTableOrder(t *testing.T) {
	table := Table{Overrides: []Entry{
		{Provider: openAI, ID: "gpt-5", Dimensions: 1},
		{Provider: openAI, ID: "gpt-5", Dimensions: 2},
	}}
	for range 20 {
		if got := table.Lookup(openAI, "gpt-5").Dimensions; got != 2 {
			t.Fatalf("dimensions %d, want the later row's 2", got)
		}
	}
}

func TestAZeroFieldDoesNotOverwrite(t *testing.T) {
	table := Table{Overrides: []Entry{
		{Provider: openAI, Prefix: true, ID: "", Role: RoleChat,
			ReasoningEfforts: []model.ReasoningEffort{"low"}, RequiredParameters: []model.Parameter{model.ParameterMaxTokens}},
		{Provider: openAI, ID: "gpt-5", Flagship: true},
	}}
	got := table.Lookup(openAI, "gpt-5")
	want := Entry{
		Role:               RoleChat,
		ReasoningEfforts:   []model.ReasoningEffort{"low"},
		RequiredParameters: []model.Parameter{model.ParameterMaxTokens},
		Flagship:           true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestASliceReplacesTheEarlierSliceAndDoesNotJoinIt(t *testing.T) {
	table := Table{Overrides: []Entry{
		{Provider: openAI, Prefix: true, ID: "o", DropsParameters: []model.Parameter{model.ParameterTemperature, model.ParameterTopP}},
		{Provider: openAI, ID: "o3", DropsParameters: []model.Parameter{model.ParameterTopK}},
	}}
	got := table.Lookup(openAI, "o3").DropsParameters
	if !slices.Equal(got, []model.Parameter{model.ParameterTopK}) {
		t.Fatalf("drops %v, want only the exact row's topK", got)
	}
}

func TestAnEmptyListReplacesAList(t *testing.T) {
	table := Table{Overrides: []Entry{
		{Provider: openAI, Prefix: true, ID: "gpt-5", DropsParameters: []model.Parameter{model.ParameterTemperature, model.ParameterTopP}},
		{Provider: openAI, ID: "gpt-5-chat-latest", DropsParameters: []model.Parameter{}},
	}}
	restored := table.Lookup(openAI, "gpt-5-chat-latest").DropsParameters
	if restored == nil || len(restored) != 0 {
		t.Fatalf("gpt-5-chat-latest drops %#v, want an empty non-nil list", restored)
	}
	if got := table.Lookup(openAI, "gpt-5-mini").DropsParameters; len(got) != 2 {
		t.Fatalf("gpt-5-mini drops %v, want the prefix row's two", got)
	}
}

func TestBoundsMergePerParameter(t *testing.T) {
	table := Table{
		Generated: []Entry{
			{Provider: openAI, ID: "gpt-5", Bounds: map[model.Parameter]Bounds{
				model.ParameterMaxTokens: {Min: 1, Max: 128000, Step: 1},
			}},
		},
		Overrides: []Entry{
			{Provider: openAI, Prefix: true, ID: "", Bounds: map[model.Parameter]Bounds{
				model.ParameterTemperature: {Min: 0, Max: 2, Step: 0.01},
				model.ParameterTopP:        {Min: 0, Max: 1, Step: 0.01},
			}},
			{Provider: openAI, ID: "gpt-5", Bounds: map[model.Parameter]Bounds{
				model.ParameterTemperature: {Min: 0, Max: 1, Step: 0.1},
			}},
		},
	}
	got := table.Lookup(openAI, "gpt-5").Bounds
	want := map[model.Parameter]Bounds{
		model.ParameterMaxTokens:   {Min: 1, Max: 128000, Step: 1},
		model.ParameterTemperature: {Min: 0, Max: 1, Step: 0.1},
		model.ParameterTopP:        {Min: 0, Max: 1, Step: 0.01},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bounds %v, want %v", got, want)
	}
}

func TestAnotherProvidersRowsDoNotMatch(t *testing.T) {
	table := Table{Overrides: []Entry{{Provider: model.ProviderTypeAnthropic, Prefix: true, ID: "", Dimensions: 1}}}
	if got := table.Lookup(openAI, "gpt-5"); !reflect.DeepEqual(got, Entry{}) {
		t.Fatalf("got %+v, want the zero Entry", got)
	}
}

func TestTheZeroTableReturnsTheZeroEntry(t *testing.T) {
	if got := (Table{}).Lookup(openAI, "gpt-5"); !reflect.DeepEqual(got, Entry{}) {
		t.Fatalf("got %+v, want the zero Entry", got)
	}
}

func TestTheEmptyIDMatchesOnlyTheDefaultRow(t *testing.T) {
	table := Table{Overrides: []Entry{
		{Provider: openAI, Prefix: true, ID: "", Dimensions: 1},
		{Provider: openAI, Prefix: true, ID: "o", Dimensions: 2},
		{Provider: openAI, ID: "o3", Dimensions: 3},
	}}
	if got := table.Lookup(openAI, "").Dimensions; got != 1 {
		t.Fatalf("dimensions %d, want the default row's 1", got)
	}
}

func TestMatchingIsCaseSensitive(t *testing.T) {
	table := Table{Overrides: []Entry{{Provider: openAI, ID: "gpt-5", Dimensions: 1}}}
	if got := table.Lookup(openAI, "GPT-5").Dimensions; got != 0 {
		t.Fatalf("dimensions %d, want no match", got)
	}
}

func TestChangingTheResultDoesNotChangeTheTable(t *testing.T) {
	table := Table{Overrides: []Entry{{
		Provider:        openAI,
		ID:              "o3",
		DropsParameters: []model.Parameter{model.ParameterTemperature},
		Bounds:          map[model.Parameter]Bounds{model.ParameterMaxTokens: {Min: 1, Max: 100, Step: 1}},
	}}}
	first := table.Lookup(openAI, "o3")
	first.DropsParameters[0] = model.ParameterTopK
	first.Bounds[model.ParameterMaxTokens] = Bounds{Min: 1, Max: 5, Step: 1}

	again := table.Lookup(openAI, "o3")
	if again.DropsParameters[0] != model.ParameterTemperature || again.Bounds[model.ParameterMaxTokens].Max != 100 {
		t.Fatalf("the second lookup returned %+v; the first caller's change reached the table", again)
	}
}
