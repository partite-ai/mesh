package configuration

import (
	"strings"
	"testing"
)

// A segment of zero takes no traffic, for every possible draw. This is the whole
// point of allowing zero: a version stays named in a route without being served.
func TestAZeroSegmentNeverTakesTraffic(t *testing.T) {
	weights := []int{
		0, // the one that must never be picked
		60,
		0, // nor this one
		40,
	}

	total, err := routeTotal(weights)
	if err != nil {
		t.Fatalf("routeTotal: %v", err)
	}
	if total != 100 {
		t.Fatalf("total = %d, want 100", total)
	}

	counts := map[int]int{}
	for chance := 1; chance <= total; chance++ {
		index, ok := segmentForChance(weights, chance)
		if !ok {
			t.Fatalf("no segment for chance %d", chance)
		}
		counts[index]++
	}

	if counts[0] != 0 || counts[2] != 0 {
		t.Fatalf("a zero-weight segment was selected: %v", counts)
	}
	if counts[1] != 60 || counts[3] != 40 {
		t.Fatalf("traffic was not split by weight: %v", counts)
	}
}

// A zero segment at the end is skipped too, which is where an off-by-one in the
// running total would show up.
func TestAZeroSegmentLastIsSkipped(t *testing.T) {
	weights := []int{100, 0}

	for chance := 1; chance <= 100; chance++ {
		if index, _ := segmentForChance(weights, chance); index != 0 {
			t.Fatalf("chance %d picked the zero-weight segment", chance)
		}
	}
}

// Every segment being zero serves nothing, which is a mistake rather than a state
// to guess at. Without an enabled flag there is no "send it all to draft" to fall
// back on.
func TestAllZeroSegmentsAreRejected(t *testing.T) {
	_, err := PickRouteSegment([]int{0, 0})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "no version takes any traffic") {
		t.Fatalf("expected the error to say the route serves nothing, got %v", err)
	}
}

func TestNoSegmentsIsRejected(t *testing.T) {
	if _, err := PickRouteSegment(nil); err == nil {
		t.Fatal("expected a route with no segments to be rejected")
	}
}

func TestANegativeWeightIsRejected(t *testing.T) {
	_, err := PickRouteSegment([]int{-1, 101})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "negative") {
		t.Fatalf("expected the error to name the negative weight, got %v", err)
	}
}
