package runtime

import (
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

func segment(weight int, version int64) configuration.RouteSegment {
	s := configuration.RouteSegment{Weight: weight}
	if version != 0 {
		s.MeshVersionID = optional.Of(configuration.MeshVersionID(version))
	}
	return s
}

// A segment of zero takes no traffic, for every possible draw. This is the whole
// point of allowing zero: a version stays named in a route without being served.
func TestAZeroSegmentNeverTakesTraffic(t *testing.T) {
	segments := []configuration.RouteSegment{
		segment(0, 1), // the one that must never be picked
		segment(60, 2),
		segment(0, 3), // nor this one
		segment(40, 4),
	}

	total, err := routeTotal(segments)
	if err != nil {
		t.Fatalf("routeTotal: %v", err)
	}
	if total != 100 {
		t.Fatalf("total = %d, want 100", total)
	}

	counts := map[int64]int{}
	for chance := 1; chance <= total; chance++ {
		got, ok := segmentForChance(segments, chance)
		if !ok {
			t.Fatalf("no segment for chance %d", chance)
		}
		counts[int64(got.MeshVersionID.Value())]++
	}

	if counts[1] != 0 || counts[3] != 0 {
		t.Fatalf("a zero-weight segment was selected: %v", counts)
	}
	if counts[2] != 60 || counts[4] != 40 {
		t.Fatalf("traffic was not split by weight: %v", counts)
	}
}

// A zero segment at the end is skipped too, which is where an off-by-one in the
// running total would show up.
func TestAZeroSegmentLastIsSkipped(t *testing.T) {
	segments := []configuration.RouteSegment{segment(100, 1), segment(0, 2)}

	for chance := 1; chance <= 100; chance++ {
		got, _ := segmentForChance(segments, chance)
		if got.MeshVersionID.Value() != configuration.MeshVersionID(1) {
			t.Fatalf("chance %d picked the zero-weight segment", chance)
		}
	}
}

// A segment with no version is the draft, and it takes traffic like any other.
func TestASegmentWithNoVersionIsTheDraft(t *testing.T) {
	segments := []configuration.RouteSegment{segment(30, 0), segment(70, 2)}

	draft, ok := segmentForChance(segments, 1)
	if !ok || draft.MeshVersionID.HasValue() {
		t.Fatalf("expected the draft segment, got %+v", draft)
	}
	versioned, ok := segmentForChance(segments, 100)
	if !ok || !versioned.MeshVersionID.HasValue() {
		t.Fatalf("expected the versioned segment, got %+v", versioned)
	}
}

// Every segment being zero serves nothing, which is a mistake rather than a state
// to guess at. Without an enabled flag there is no "send it all to draft" to fall
// back on.
func TestAllZeroSegmentsAreRejected(t *testing.T) {
	_, err := routeTotal([]configuration.RouteSegment{segment(0, 1), segment(0, 2)})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "no version takes any traffic") {
		t.Fatalf("expected the error to say the route serves nothing, got %v", err)
	}
}

func TestNoSegmentsIsRejected(t *testing.T) {
	if _, err := routeTotal(nil); err == nil {
		t.Fatal("expected a route with no segments to be rejected")
	}
}

func TestANegativeWeightIsRejected(t *testing.T) {
	_, err := routeTotal([]configuration.RouteSegment{segment(-1, 1), segment(101, 2)})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "negative") {
		t.Fatalf("expected the error to name the negative weight, got %v", err)
	}
}
