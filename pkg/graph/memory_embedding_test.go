package graph

import (
	"slices"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// A store that embeds nothing needs no embedding profile.
func TestAStoreThatEmbedsNothingNeedsNoProfile(t *testing.T) {
	if err := checkMemoryStoreEmbedding(false, false); err != nil {
		t.Errorf("a store with no scope was refused: %v", err)
	}
	if err := checkMemoryStoreEmbedding(false, false,
		memoryScopeWork{key: "support"}); err != nil {
		t.Errorf("a scope that neither extracts nor consolidates was refused: %v", err)
	}
}

// Each of the three things that make a store embed needs a profile, and naming
// one allows every case.
func TestWhatMakesAStoreNeedAnEmbeddingProfile(t *testing.T) {
	for _, held := range []struct {
		name         string
		indexMessage bool
		scope        memoryScopeWork
		want         string
	}{
		{
			name:         "indexing the messages of a conversation",
			indexMessage: true,
			want:         "indexes conversation messages",
		},
		{
			name:  "a scope that extracts facts",
			scope: memoryScopeWork{key: "support", extract: true},
			want:  `scope "support" extracts facts`,
		},
		{
			name:  "a scope that consolidates facts",
			scope: memoryScopeWork{key: "support", consolidate: true},
			want:  `scope "support" consolidates facts`,
		},
	} {
		t.Run(held.name, func(t *testing.T) {
			err := checkMemoryStoreEmbedding(held.indexMessage, false, held.scope)
			if err == nil {
				t.Fatal("a store that must embed was allowed with no embedding profile")
			}
			if !strings.Contains(err.Error(), held.want) {
				t.Errorf("the refusal reads %q, want it to state %q", err, held.want)
			}
			if err := checkMemoryStoreEmbedding(held.indexMessage, true, held.scope); err != nil {
				t.Errorf("a store that names a profile was refused: %v", err)
			}
		})
	}
}

// The scope that is named is the one that needs the profile, so a store with
// several scopes says which of them the rule is about.
func TestTheRefusalNamesTheScopeThatNeedsTheProfile(t *testing.T) {
	err := checkMemoryStoreEmbedding(false, false,
		memoryScopeWork{key: "quiet"},
		memoryScopeWork{key: "loud", consolidate: true})
	if err == nil {
		t.Fatal("a store with a scope that consolidates was allowed with no embedding profile")
	}
	if !strings.Contains(err.Error(), `"loud"`) {
		t.Errorf("the refusal reads %q, want it to name the scope that consolidates", err)
	}
}

// An update is checked against the scope as it stands once the update is
// applied, so a field the update leaves out keeps what the scope holds. The key
// is not one an update can set: it is fixed for the life of the scope.
func TestWhatAScopeDoesAfterAnUpdate(t *testing.T) {
	held := &configuration.MemoryStoreScope{
		Key:                  "support",
		ExtractionEnabled:    false,
		ConsolidationEnabled: true,
	}

	got := memoryScopeWorkAfter(held, model.UpdateMemoryStoreScope{})
	if got != (memoryScopeWork{key: "support", consolidate: true}) {
		t.Errorf("an update that states nothing made the scope %+v, want what it held", got)
	}

	got = memoryScopeWorkAfter(held, model.UpdateMemoryStoreScope{
		ExtractionEnabled:    omit(true),
		ConsolidationEnabled: omit(false),
	})
	want := memoryScopeWork{key: "support", extract: true, consolidate: false}
	if got != want {
		t.Errorf("an update made the scope %+v, want %+v", got, want)
	}
}

// A scope that is turned off no longer makes its store embed, so clearing the
// profile of that store is allowed.
func TestAScopeThatIsTurnedOffNeedsNoProfile(t *testing.T) {
	held := &configuration.MemoryStoreScope{Key: "support", ExtractionEnabled: true}
	after := memoryScopeWorkAfter(held, model.UpdateMemoryStoreScope{
		ExtractionEnabled: omit(false),
	})
	if err := checkMemoryStoreEmbedding(false, false, after); err != nil {
		t.Errorf("a scope that stopped extracting was refused: %v", err)
	}
}

// What a caller asked a new scope to do is read from the input, both layers of
// it.
func TestWhatANewScopeAsksFor(t *testing.T) {
	got := memoryScopeWorkOfInput(&model.NewMemoryStoreScope{
		Key:                  "support",
		ExtractionEnabled:    true,
		ConsolidationEnabled: true,
	})
	want := memoryScopeWork{key: "support", extract: true, consolidate: true}
	if got != want {
		t.Errorf("memoryScopeWorkOfInput() = %+v, want %+v", got, want)
	}
}

// omit is a value that a caller stated, as gqlgen hands one over.
func omit[T any](v T) graphql.Omittable[*T] {
	return graphql.OmittableOf(&v)
}

// scope is one scope a store holds, as the tests of the plan read one. The key
// names it.
func scope(id int64, key string, extract, consolidate bool) *configuration.MemoryStoreScope {
	return &configuration.MemoryStoreScope{
		ID:                   configuration.MemoryStoreScopeID(id),
		Key:                  key,
		Value:                key,
		Kind:                 configuration.MemoryStoreScopeKindUnsliced,
		ExtractionEnabled:    extract,
		ConsolidationEnabled: consolidate,
	}
}

// keys is what a plan says the store holds once it has run.
func keys(works []memoryScopeWork) []string {
	out := make([]string, 0, len(works))
	for _, work := range works {
		out = append(out, work.key)
	}
	return out
}

// A plan lists what is removed, what is changed and what is written, and the
// scopes the store is left with.
func TestAPlanReadsWhatAnUpdateDoesToTheScopes(t *testing.T) {
	held := []*configuration.MemoryStoreScope{
		scope(1, "gone", true, false),
		scope(2, "changed", true, false),
		scope(3, "left alone", false, true),
	}
	plan, err := planMemoryStoreScopes(held, model.UpdateMemoryStore{
		DeleteScopeIDs: graphql.OmittableOf([]configuration.MemoryStoreScopeID{
			configuration.MemoryStoreScopeID(1),
		}),
		UpdateScopes: graphql.OmittableOf([]*model.MemoryStoreScopeEdit{{
			ID:      configuration.MemoryStoreScopeID(2),
			Changes: &model.UpdateMemoryStoreScope{ExtractionEnabled: omit(false)},
		}}),
		CreateScopes: graphql.OmittableOf([]*model.NewMemoryStoreScope{{
			Key: "written", Value: omit("alpha"),
			Kind: model.MemoryScopeKindUnsliced,
		}}),
	})
	if err != nil {
		t.Fatalf("planMemoryStoreScopes() = %v", err)
	}
	if len(plan.remove) != 1 || plan.remove[0] != configuration.MemoryStoreScopeID(1) {
		t.Errorf("the plan removes %v, want the one scope the update named", plan.remove)
	}
	if len(plan.change) != 1 || plan.change[0].id != configuration.MemoryStoreScopeID(2) {
		t.Errorf("the plan changes %v, want the one scope the update named", plan.change)
	}
	if len(plan.add) != 1 || plan.add[0].Key != "written" {
		t.Errorf("the plan writes %v, want the one scope the update named", plan.add)
	}

	got := keys(plan.works)
	want := []string{"changed", "left alone", "written"}
	if !slices.Equal(got, want) {
		t.Errorf("the store is left with %v, want %v", got, want)
	}
	// The scope that stopped extracting is read as it stands after the change.
	for _, work := range plan.works {
		if work.key == "changed" && work.extract {
			t.Error("a scope that stopped extracting is still read as one that extracts")
		}
	}
}

// A store whose every scope is stopped or removed by the same update may have
// its embedding profile cleared, which is what one call is for.
func TestAnUpdateMayClearTheProfileAndStopTheScopesTogether(t *testing.T) {
	held := []*configuration.MemoryStoreScope{
		scope(1, "extracts", true, false),
		scope(2, "consolidates", false, true),
	}
	plan, err := planMemoryStoreScopes(held, model.UpdateMemoryStore{
		DeleteScopeIDs: graphql.OmittableOf([]configuration.MemoryStoreScopeID{
			configuration.MemoryStoreScopeID(1),
		}),
		UpdateScopes: graphql.OmittableOf([]*model.MemoryStoreScopeEdit{{
			ID:      configuration.MemoryStoreScopeID(2),
			Changes: &model.UpdateMemoryStoreScope{ConsolidationEnabled: omit(false)},
		}}),
	})
	if err != nil {
		t.Fatalf("planMemoryStoreScopes() = %v", err)
	}
	if err := checkMemoryStoreEmbedding(false, false, plan.works...); err != nil {
		t.Errorf("clearing the profile beside the scopes that needed it was refused: %v", err)
	}

	// The same update without the scope changes is refused.
	bare, err := planMemoryStoreScopes(held, model.UpdateMemoryStore{})
	if err != nil {
		t.Fatalf("planMemoryStoreScopes() = %v", err)
	}
	if err := checkMemoryStoreEmbedding(false, false, bare.works...); err == nil {
		t.Error("clearing the profile on its own was allowed")
	}
}

// A plan is refused where it names a scope of another store, or one scope more
// than one time.
func TestAPlanRefusesAScopeItCannotChange(t *testing.T) {
	held := []*configuration.MemoryStoreScope{scope(1, "support", false, false)}

	_, err := planMemoryStoreScopes(held, model.UpdateMemoryStore{
		DeleteScopeIDs: graphql.OmittableOf([]configuration.MemoryStoreScopeID{
			configuration.MemoryStoreScopeID(9),
		}),
	})
	if err == nil {
		t.Error("a plan took a scope of another store")
	}

	_, err = planMemoryStoreScopes(held, model.UpdateMemoryStore{
		DeleteScopeIDs: graphql.OmittableOf([]configuration.MemoryStoreScopeID{
			configuration.MemoryStoreScopeID(1),
		}),
		UpdateScopes: graphql.OmittableOf([]*model.MemoryStoreScopeEdit{{
			ID:      configuration.MemoryStoreScopeID(1),
			Changes: &model.UpdateMemoryStoreScope{},
		}}),
	})
	if err == nil {
		t.Error("a plan removed and changed one scope together")
	}
}

// The rules of a scope that is written are the ones the standalone mutations
// apply: a sliced scope gives the key it slices by, and an unsliced scope
// gives the value it applies.
func TestAPlanAppliesTheRulesOfEachScope(t *testing.T) {
	held := []*configuration.MemoryStoreScope{{
		ID:   configuration.MemoryStoreScopeID(1),
		Kind: configuration.MemoryStoreScopeKindSliced, Key: "user", Match: "user",
	}}

	if _, err := planMemoryStoreScopes(held, model.UpdateMemoryStore{
		CreateScopes: graphql.OmittableOf([]*model.NewMemoryStoreScope{{
			Key: "team", Kind: model.MemoryScopeKindSliced,
		}}),
	}); err == nil {
		t.Error("a plan wrote a sliced scope with no match")
	}

	if _, err := planMemoryStoreScopes(held, model.UpdateMemoryStore{
		CreateScopes: graphql.OmittableOf([]*model.NewMemoryStoreScope{{
			Key: "team", Kind: model.MemoryScopeKindUnsliced,
		}}),
	}); err == nil {
		t.Error("a plan wrote an unsliced scope with no value")
	}

	if _, err := planMemoryStoreScopes(held, model.UpdateMemoryStore{
		CreateScopes: graphql.OmittableOf([]*model.NewMemoryStoreScope{{
			Key: "team", Value: omit("all"), Kind: model.MemoryScopeKindUnsliced,
			ExtractionEnabled: true,
		}}),
	}); err == nil {
		t.Error("a plan wrote a scope that extracts with no extraction model profile")
	}
}
