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

// Boundary returns the compiled boundary id, saved at updatedAt. load reads
// its definition, and is called only when the boundary isn't compiled as it
// was saved then.
func (c *Cache) Boundary(id string, updatedAt time.Time, load func() (*Definition, error)) (*Boundary, error) {
	c.mu.Lock()
	cached, ok := c.compiled[id]
	c.mu.Unlock()
	if ok && cached.updatedAt.Equal(updatedAt) {
		return cached.boundary, nil
	}
	definition, err := load()
	if err != nil {
		return nil, fmt.Errorf("boundary %s: %w", id, err)
	}
	compiled, err := Compile(id, definition)
	if err != nil {
		return nil, fmt.Errorf("boundary %s: %w", id, err)
	}
	c.mu.Lock()
	c.compiled[id] = cachedBoundary{updatedAt: updatedAt, boundary: compiled}
	c.mu.Unlock()
	return compiled, nil
}
