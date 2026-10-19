package policy

import (
	"fmt"
	"sync"
	"time"
)

// Cache keeps compiled policies, so a policy is compiled once for each time
// it is saved.
type Cache struct {
	mu       sync.Mutex
	compiled map[string]cachedPolicy
}

type cachedPolicy struct {
	updatedAt time.Time
	policy    *Policy
}

func NewCache() *Cache {
	return &Cache{compiled: map[string]cachedPolicy{}}
}

// Policy returns the compiled policy id, saved at updatedAt with document.
func (c *Cache) Policy(id string, updatedAt time.Time, document string) (*Policy, error) {
	c.mu.Lock()
	cached, ok := c.compiled[id]
	c.mu.Unlock()
	if ok && cached.updatedAt.Equal(updatedAt) {
		return cached.policy, nil
	}
	compiled, err := Parse(id, document)
	if err != nil {
		return nil, fmt.Errorf("policy %s: %w", id, err)
	}
	c.mu.Lock()
	c.compiled[id] = cachedPolicy{updatedAt: updatedAt, policy: compiled}
	c.mu.Unlock()
	return compiled, nil
}
