package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// A memory store's intervals are 0, for the default, or at least a minute.
// Creating or updating a store with a shorter one is refused before anything
// is read or written.
func TestAMemoryStoreIntervalUnderAMinuteIsRefused(t *testing.T) {
	for _, tc := range []struct {
		extract, consolidate int
		refused              string
	}{
		{0, 0, ""},
		{60, 3600, ""},
		{59, 0, "extractIntervalSeconds"},
		{0, 1, "consolidateIntervalSeconds"},
		{-5, 0, "extractIntervalSeconds"},
	} {
		err := checkMemoryStoreIntervals(tc.extract, tc.consolidate)
		if tc.refused == "" && err != nil || tc.refused != "" && (err == nil || !strings.Contains(err.Error(), tc.refused)) {
			t.Errorf("intervals %d and %d: %v; want refused for %q", tc.extract, tc.consolidate, err, tc.refused)
		}
	}

	m := &mutationResolver{&Resolver{}}
	ctx := context.Background()
	if _, err := m.CreateMemoryStore(ctx, model.NewMemoryStore{Name: "support", ExtractIntervalSeconds: 1}); err == nil || !strings.Contains(err.Error(), "extractIntervalSeconds") {
		t.Errorf("creating a store with a 1-second interval: %v; want it refused", err)
	}
	thirty := 30
	if _, err := m.UpdateMemoryStore(ctx, common.EntityID[configuration.MemoryStore](1), model.UpdateMemoryStore{ConsolidateIntervalSeconds: graphql.OmittableOf(&thirty)}); err == nil || !strings.Contains(err.Error(), "consolidateIntervalSeconds") {
		t.Errorf("updating a store to a 30-second interval: %v; want it refused", err)
	}
}
