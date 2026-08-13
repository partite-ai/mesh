package mcp

import (
	"context"
	"maps"
	"slices"
	"sync"
)

type MemSIHRuntimeInfoStore struct {
	mu                sync.Mutex
	activeRuntimeInfo map[string]map[*SIHConnectionRuntimeInfo]struct{}
	lastRuntimeInfo   map[string]*SIHConnectionRuntimeInfo
	waiters           map[string]chan struct{}
}

func NewMemSIHRuntimeInfoStore() *MemSIHRuntimeInfoStore {
	return &MemSIHRuntimeInfoStore{
		activeRuntimeInfo: make(map[string]map[*SIHConnectionRuntimeInfo]struct{}),
		lastRuntimeInfo:   make(map[string]*SIHConnectionRuntimeInfo),
		waiters:           make(map[string]chan struct{}),
	}
}

func (s *MemSIHRuntimeInfoStore) AddConnectionRuntimeInfo(ctx context.Context, connectionID string, info *SIHConnectionRuntimeInfo) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.activeRuntimeInfo[connectionID]; !exists {
		s.activeRuntimeInfo[connectionID] = make(map[*SIHConnectionRuntimeInfo]struct{})
	}
	s.activeRuntimeInfo[connectionID][info] = struct{}{}
	s.setLastRuntimeInfoLocked(connectionID)

	if waiter, exists := s.waiters[connectionID]; exists {
		close(waiter)
		delete(s.waiters, connectionID)
	}

	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.activeRuntimeInfo[connectionID], info)
		s.setLastRuntimeInfoLocked(connectionID)
	}, nil
}

func (s *MemSIHRuntimeInfoStore) GetConnectionRuntimeInfo(ctx context.Context, connectionID string) (*SIHConnectionRuntimeInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	lri, ok := s.lastRuntimeInfo[connectionID]
	if !ok {
		waiter, exists := s.waiters[connectionID]
		if !exists {
			waiter = make(chan struct{})
			s.waiters[connectionID] = waiter
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			s.mu.Lock()
			return nil, ctx.Err()
		case <-waiter:
		}
		s.mu.Lock()
		lri = s.lastRuntimeInfo[connectionID]
	}

	return lri, nil
}

func (s *MemSIHRuntimeInfoStore) setLastRuntimeInfoLocked(connectionID string) {
	activeInfos := s.activeRuntimeInfo[connectionID]
	if len(activeInfos) == 0 {
		return
	}
	var protocolVersion string
	var tools map[string]*ToolDefinition
	for info := range activeInfos {
		if protocolVersion == "" || info.ProtocolVersion < protocolVersion {
			protocolVersion = info.ProtocolVersion
		}

		if tools == nil {
			tools = make(map[string]*ToolDefinition)
			for _, tool := range info.Tools {
				tools[tool.Name] = tool
			}
		} else {
			for toolName := range tools {
				exists := false
				for _, tool := range info.Tools {
					if tool.Name == toolName {
						exists = true
						break
					}
				}
				if !exists {
					delete(tools, toolName)
				}
			}
		}
	}

	s.lastRuntimeInfo[connectionID] = &SIHConnectionRuntimeInfo{
		ProtocolVersion: protocolVersion,
		Tools:           slices.Collect(maps.Values(tools)),
	}
}
