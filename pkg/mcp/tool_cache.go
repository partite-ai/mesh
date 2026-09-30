package mcp

import (
	"context"
	"sync"
	"time"
)

// toolCacheTTL is how long a fetched tool list is trusted.
//
// The list is cached against the transport, which now outlives any one
// conversation, so something has to notice a server that has been redeployed.
// notifications/tools/list_changed does when it arrives, but a 2026-07-28 server
// is stateless and has no stream to send it on — so for those the TTL is not a
// backstop, it is the whole of the invalidation, and it is short for that reason.
const toolCacheTTL = time.Minute

// toolCache caches the tool list for a transport. Tools are fetched on first use,
// dropped when the server reports the list changed, and re-read once the cached
// copy is older than [toolCacheTTL].
type toolCache struct {
	mu        sync.Mutex
	tools     []*ToolDefinition
	fetchedAt time.Time
	// generation is bumped whenever the server reports the tool list changed,
	// so a fetch that was already in flight does not cache a stale list.
	generation uint64
}

// getToolsVia returns the cached tool list, calling fetch when it is absent or
// stale.
func (s *toolCache) getToolsVia(ctx context.Context, fetch func(context.Context) ([]*ToolDefinition, error)) ([]*ToolDefinition, error) {
	s.mu.Lock()
	if s.tools != nil && time.Since(s.fetchedAt) < toolCacheTTL {
		tools := s.tools
		s.mu.Unlock()
		return tools, nil
	}
	generation := s.generation
	s.mu.Unlock()

	// fetch runs without the lock held: a server can report the tool list
	// changed while tools/list is in flight, and that path needs the lock.
	tools, err := fetch(ctx)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation == generation {
		s.tools = tools
		s.fetchedAt = time.Now()
	}
	return tools, nil
}

func (s *toolCache) setTools(tools []*ToolDefinition) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = tools
	s.fetchedAt = time.Now()
}

func (s *toolCache) resetTools() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = nil
	s.fetchedAt = time.Time{}
	s.generation++
}
