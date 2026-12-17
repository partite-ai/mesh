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
	inFlight   *toolFetch
}

type toolFetch struct {
	generation uint64
	waiters    int
	cancel     context.CancelFunc
	done       chan struct{}
	tools      []*ToolDefinition
	err        error
}

// getToolsVia returns the cached tool list, calling fetch when it is absent or
// stale. Concurrent callers for the same generation share a single in-flight
// fetch while respecting each caller's context cancellation.
func (s *toolCache) getToolsVia(ctx context.Context, fetch func(context.Context) ([]*ToolDefinition, error)) ([]*ToolDefinition, error) {
	s.mu.Lock()
	if s.tools != nil && time.Since(s.fetchedAt) < toolCacheTTL {
		tools := s.tools
		s.mu.Unlock()
		return tools, nil
	}
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return nil, err
	}

	var flight *toolFetch
	var leader bool
	var fetchCtx context.Context
	if s.inFlight != nil && s.inFlight.generation == s.generation {
		flight = s.inFlight
		flight.waiters++
	} else {
		var cancel context.CancelFunc
		fetchCtx, cancel = context.WithCancel(context.Background())
		flight = &toolFetch{
			generation: s.generation,
			waiters:    1,
			cancel:     cancel,
			done:       make(chan struct{}),
		}
		s.inFlight = flight
		leader = true
	}
	s.mu.Unlock()

	if leader {
		// fetch runs without the lock held: a server can report the tool list
		// changed while tools/list is in flight, and that path needs the lock.
		go func() {
			defer flight.cancel()
			tools, err := fetch(fetchCtx)

			s.mu.Lock()
			if s.inFlight == flight {
				s.inFlight = nil
			}
			if err == nil && s.generation == flight.generation {
				s.tools = tools
				s.fetchedAt = time.Now()
			}
			s.mu.Unlock()

			flight.tools = tools
			flight.err = err
			close(flight.done)
		}()
	}

	select {
	case <-flight.done:
		return flight.tools, flight.err
	case <-ctx.Done():
		s.mu.Lock()
		flight.waiters--
		last := flight.waiters == 0
		if last && s.inFlight == flight {
			s.inFlight = nil
		}
		s.mu.Unlock()
		if last {
			flight.cancel()
		}
		return nil, ctx.Err()
	}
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
	s.inFlight = nil
}
