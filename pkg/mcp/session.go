package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

type baseSession struct {
	mu           sync.Mutex
	sessionState SessionState
	cacheHooks   SessionCacheHooks
}

func (s *baseSession) getTools(ctx context.Context, sendRequest func(context.Context, *jsonRPCRequest) (*JSONRPCResponse, error)) ([]*ToolDefinition, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var wrapper func(context.Context, func(*SessionState) error) error
	if s.cacheHooks != nil {
		wrapper = s.cacheHooks.DoLocked
	} else {
		wrapper = func(ctx context.Context, fn func(*SessionState) error) error {
			return fn(&SessionState{
				Tools: s.sessionState.Tools,
			})
		}
	}

	var tools []*ToolDefinition
	err := wrapper(ctx, func(state *SessionState) error {
		if state.Tools != nil {
			tools = state.Tools
			return nil
		}

		request := jsonRPCRequest{
			JSONRPC: "2.0",
			Method:  "tools/list",
			ID:      generateRequestID(),
			Params:  map[string]any{},
		}
		response, err := sendRequest(ctx, &request)
		if err != nil {
			return fmt.Errorf("failed to list tools: %w", err)
		}
		if response.Error != nil {
			return fmt.Errorf("failed to list tools: %s", response.Error.Message)
		}
		var rawTools listToolsResult
		if err := json.Unmarshal(response.Result, &rawTools); err != nil {
			return fmt.Errorf("failed to unmarshal tools: %w", err)
		}

		tools = createToolDefinitions(&rawTools)
		return nil
	})

	if err != nil {
		return nil, err
	}
	s.sessionState.Tools = tools
	return tools, nil
}

func (s *baseSession) resetTools() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionState.Tools = nil
}

func (s *baseSession) setSessionID(ctx context.Context, sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionState.SessionID = sessionID
	if s.cacheHooks != nil {
		copy := s.sessionState
		s.cacheHooks.OnStateChange(ctx, &copy)
	}
}

func (s *baseSession) IsStateful() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionState.SessionID != ""
}

func (s *baseSession) onDestroy(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cacheHooks != nil {
		s.cacheHooks.OnSessionDestroyed(ctx)
	}
}

func (s *baseSession) GetState() *SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := s.sessionState
	return &copy
}
