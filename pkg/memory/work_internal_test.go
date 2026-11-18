package memory

import (
	"testing"
	"time"
)

// The planner runs each layer of a store on the interval that store names, and
// the two layers keep their own clocks.
func TestEachLayerOfAStoreIsPlannedOnItsOwnInterval(t *testing.T) {
	store := &Store{
		ExtractIntervalSeconds:     60,
		ConsolidateIntervalSeconds: 300,
	}
	start := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)

	// A store the planner has not seen is due at once.
	extract, consolidate, at := dueLayers(storeSchedule{}, store, start)
	if !extract || !consolidate {
		t.Fatalf("a store that was never planned = extract %v, consolidate %v, want both", extract, consolidate)
	}

	// Nothing is due again until its interval has passed.
	for _, after := range []time.Duration{time.Second, 30 * time.Second, 59 * time.Second} {
		extract, consolidate, _ = dueLayers(at, store, start.Add(after))
		if extract || consolidate {
			t.Errorf("%s after a run = extract %v, consolidate %v, want neither", after, extract, consolidate)
		}
	}

	// The extraction interval passes first, and it alone runs.
	extract, consolidate, at = dueLayers(at, store, start.Add(time.Minute))
	if !extract || consolidate {
		t.Errorf("a minute after a run = extract %v, consolidate %v, want the extraction alone", extract, consolidate)
	}

	// The consolidation interval passes at five minutes, and both are due: the
	// extraction has had four more minutes of its own by then.
	extract, consolidate, _ = dueLayers(at, store, start.Add(5*time.Minute))
	if !extract || !consolidate {
		t.Errorf("five minutes after a run = extract %v, consolidate %v, want both", extract, consolidate)
	}
}

// A store that has no interval takes the default of each layer.
func TestAStoreThatNamesNoIntervalTakesTheDefaults(t *testing.T) {
	store := &Store{}
	start := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)

	_, _, at := dueLayers(storeSchedule{}, store, start)
	if got := at.extract.Sub(start); got != DefaultExtractInterval {
		t.Errorf("the extraction runs again in %s, want the default of %s", got, DefaultExtractInterval)
	}
	if got := at.consolidate.Sub(start); got != DefaultConsolidateInterval {
		t.Errorf("the consolidation runs again in %s, want the default of %s", got, DefaultConsolidateInterval)
	}
}

// Each kind of work runs in a pool of its own, and every kind the engine runs
// belongs to one.
func TestEveryKindOfWorkBelongsToOnePool(t *testing.T) {
	poolOfKind := map[string]string{}
	for _, pool := range pools {
		if pool.size(workers{}) <= 0 {
			t.Errorf("the %s pool has no default size", pool.name)
		}
		for _, kind := range pool.types {
			if other, ok := poolOfKind[string(kind)]; ok {
				t.Errorf("%s is taken by the %s pool and the %s pool", kind, other, pool.name)
			}
			poolOfKind[string(kind)] = pool.name
		}
	}
	for _, kind := range []string{"extract", "merge_facts", "consolidate", "embed"} {
		if _, ok := poolOfKind[kind]; !ok {
			t.Errorf("no pool takes %s, so that work would stay in the queue", kind)
		}
	}
}

// A store that names an interval under the minimum, as one could before the
// minimum was checked, is planned at the minimum.
func TestAnIntervalUnderTheMinimumIsPlannedAtTheMinimum(t *testing.T) {
	store := &Store{ExtractIntervalSeconds: 1, ConsolidateIntervalSeconds: 30}
	start := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)

	_, _, at := dueLayers(storeSchedule{}, store, start)
	if got := at.extract.Sub(start); got != MinInterval {
		t.Errorf("the extraction runs again in %s, want the minimum of %s", got, MinInterval)
	}
	if got := at.consolidate.Sub(start); got != MinInterval {
		t.Errorf("the consolidation runs again in %s, want the minimum of %s", got, MinInterval)
	}
}
