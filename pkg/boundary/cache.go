package boundary

import (
	"container/list"
	"fmt"
	"sync"
	"time"
)

// cacheBudget is about how much memory a Cache's compiled boundaries may
// hold. It holds hundreds of the usual boundaries, and several at the size
// limit.
const cacheBudget = 64 << 20

// Cache keeps compiled boundaries, so a boundary is compiled once for each
// time it is saved. When the boundaries it keeps would hold more than
// cacheBudget, it drops those used least recently, and compiles them again
// if they are used again.
type Cache struct {
	mu sync.Mutex
	// recent holds a *cachedBoundary for each boundary kept, the most
	// recently used first.
	recent        *list.List
	byID          map[string]*list.Element
	compiledBytes int
	// budget is cacheBudget, but for tests.
	budget int
}

type cachedBoundary struct {
	id        string
	updatedAt time.Time
	boundary  *Boundary
}

func NewCache() *Cache {
	return &Cache{recent: list.New(), byID: map[string]*list.Element{}, budget: cacheBudget}
}

// Boundary returns the compiled boundary id, saved at updatedAt. load reads
// its definition, and is called only when the boundary isn't compiled as it
// was saved then.
func (c *Cache) Boundary(id string, updatedAt time.Time, load func() (*Definition, error)) (*Boundary, error) {
	c.mu.Lock()
	if element, ok := c.byID[id]; ok {
		cached := element.Value.(*cachedBoundary)
		if cached.updatedAt.Equal(updatedAt) {
			c.recent.MoveToFront(element)
			c.mu.Unlock()
			return cached.boundary, nil
		}
	}
	c.mu.Unlock()

	definition, err := load()
	if err != nil {
		return nil, fmt.Errorf("boundary %s: %w", id, err)
	}
	compiled, err := Compile(id, definition)
	if err != nil {
		return nil, fmt.Errorf("boundary %s: %w", id, err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.byID[id]; ok {
		c.remove(element)
	}
	c.byID[id] = c.recent.PushFront(&cachedBoundary{id: id, updatedAt: updatedAt, boundary: compiled})
	c.compiledBytes += compiled.compiledBytes
	for c.compiledBytes > c.budget && c.recent.Len() > 1 {
		c.remove(c.recent.Back())
	}
	return compiled, nil
}

func (c *Cache) remove(element *list.Element) {
	cached := c.recent.Remove(element).(*cachedBoundary)
	delete(c.byID, cached.id)
	c.compiledBytes -= cached.boundary.compiledBytes
}
