package boundary

import (
	"fmt"
	"sync"
	"time"
)

// Cache keeps compiled boundaries, so a boundary is compiled once for each
// time it is saved.
type Cache struct {
	mu       sync.Mutex
	compiled map[string]cachedBoundary
}

type cachedBoundary struct {
	updatedAt time.Time
	boundary  *Boundary
}

func NewCache() *Cache {
	return &Cache{compiled: map[string]cachedBoundary{}}
}

// Boundary returns the compiled boundary id, saved at updatedAt with
// document.
func (c *Cache) Boundary(id string, updatedAt time.Time, document string) (*Boundary, error) {
	c.mu.Lock()
	cached, ok := c.compiled[id]
	c.mu.Unlock()
	if ok && cached.updatedAt.Equal(updatedAt) {
		return cached.boundary, nil
	}
	compiled, err := Parse(id, document)
	if err != nil {
		return nil, fmt.Errorf("boundary %s: %w", id, err)
	}
	c.mu.Lock()
	c.compiled[id] = cachedBoundary{updatedAt: updatedAt, boundary: compiled}
	c.mu.Unlock()
	return compiled, nil
}
