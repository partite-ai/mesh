package configuration

import (
	"fmt"
	"math/rand/v2"
)

// PickRouteSegment picks the segment of a route a request is served by, at
// random in proportion to the segments' weights, and returns its index.
//
// It takes the weights rather than the segments so that a mesh with cloud
// config, which has the route from the cloud and not from this package, picks
// the same way.
func PickRouteSegment(weights []int) (int, error) {
	total, err := routeTotal(weights)
	if err != nil {
		return 0, err
	}
	index, ok := segmentForChance(weights, rand.IntN(total)+1)
	if !ok {
		// Unreachable: the weights sum to total and the draw is within it.
		return 0, fmt.Errorf("the draw picked no segment")
	}
	return index, nil
}

// routeTotal sums a route's weights.
//
// Zero is a valid weight for a segment: it takes no traffic, which is how a version
// stays named in a route without being served. Every segment being zero is not,
// because then the route serves nothing and there is no sensible version to pick.
func routeTotal(weights []int) (int, error) {
	total := 0
	for _, weight := range weights {
		if weight < 0 {
			return 0, fmt.Errorf("a segment has a negative weight")
		}
		total += weight
	}
	if total == 0 {
		return 0, fmt.Errorf("every segment is zero, so no version takes any traffic")
	}
	return total, nil
}

// segmentForChance returns the index of the segment a draw lands on, where
// chance runs from one to the total of the weights.
//
// A zero-weight segment can never be returned: it does not move the running total,
// so a draw of at least one always passes over it.
func segmentForChance(weights []int, chance int) (int, bool) {
	cumulative := 0
	for index, weight := range weights {
		cumulative += weight
		if chance <= cumulative {
			return index, true
		}
	}
	return 0, false
}
