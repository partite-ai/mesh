package boundary

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// largeDefinition is a boundary with about expressionBytes bytes of
// expressions.
func largeDefinition(expressionBytes int) *Definition {
	var conditions []string
	for i := 0; len(strings.Join(conditions, " || ")) < expressionBytes-100; i++ {
		conditions = append(conditions, fmt.Sprintf(`mesh.name == "mesh-%d"`, i))
	}
	return &Definition{Name: "large", Rules: []RuleDefinition{
		{Name: "deny", Action: RequestCreate, Effect: Deny, When: strings.Join(conditions, " || ")},
	}}
}

func TestABoundaryOverTheExpressionLimitIsRefused(t *testing.T) {
	if _, err := Compile("b", largeDefinition(maxExpressionBytes)); err != nil {
		t.Fatalf("a boundary at the limit: %v", err)
	}
	_, err := Compile("b", largeDefinition(maxExpressionBytes+1000))
	if err == nil || !strings.Contains(err.Error(), "bytes of expressions; the limit is") {
		t.Fatalf("a boundary over the limit: err = %v, want it refused", err)
	}
}

// The cache keeps what fits in its budget, and drops the boundaries used
// least recently to make room.
func TestTheCacheDropsTheLeastRecentlyUsedBoundariesOverItsBudget(t *testing.T) {
	cache := NewCache()
	definition := largeDefinition(1000)
	compiled, err := Compile("b", definition)
	if err != nil {
		t.Fatal(err)
	}
	// Room for three.
	cache.budget = 3 * compiled.compiledBytes
	saved := time.Now()
	loads := map[string]int{}
	use := func(id string) {
		t.Helper()
		if _, err := cache.Boundary(id, saved, func() (*Definition, error) {
			loads[id]++
			return definition, nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	for i := range 10 {
		use(fmt.Sprint("b", i))
		if cache.compiledBytes > cache.budget {
			t.Fatalf("after %d boundaries the cache holds about %d bytes, over its budget of %d", i+1, cache.compiledBytes, cache.budget)
		}
	}
	use("b9")
	if loads["b9"] != 1 {
		t.Errorf("the most recently used boundary was compiled %d times, want once", loads["b9"])
	}
	use("b0")
	if loads["b0"] != 2 {
		t.Errorf("the least recently used boundary was compiled %d times, want it dropped and compiled again", loads["b0"])
	}
}
