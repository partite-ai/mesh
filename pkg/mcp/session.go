package mcp

import (
	"context"
	"sync"
)

// baseSession caches the tool list for a session. Tools are fetched on first
// use and dropped when the server reports the list changed.
type baseSession struct {
	mu    sync.Mutex
	tools []*ToolDefinition
	// generation is bumped whenever the server reports the tool list changed,
	// so a fetch that was already in flight does not cache a stale list.
	generation uint64
}

// getToolsVia returns the cached tool list, calling fetch when it is absent.
func (s *baseSession) getToolsVia(ctx context.Context, fetch func(context.Context) ([]*ToolDefinition, error)) ([]*ToolDefinition, error) {
	s.mu.Lock()
	if s.tools != nil {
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
	}
	return tools, nil
}

func (s *baseSession) setTools(tools []*ToolDefinition) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = tools
}

func (s *baseSession) resetTools() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tools = nil
	s.generation++
}
