package main

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type memoryStore struct {
	data      map[string]serializable.Value
	requestID conversation.RequestID
	nodeID    string
}

func (s memoryStore) Get(ctx context.Context, scope memory.Scope, key string) (serializable.Value, error) {
	return s.data[s.memoryKey(scope, key)], nil
}

func (s memoryStore) Set(ctx context.Context, scope memory.Scope, key string, value serializable.Value) error {
	s.data[s.memoryKey(scope, key)] = value
	return nil
}

func (s memoryStore) Clear(ctx context.Context, scope memory.Scope, key string) error {
	delete(s.data, s.memoryKey(scope, key))
	return nil
}

func (s memoryStore) memoryKey(scope memory.Scope, key string) string {
	switch scope {
	case memory.ScopeGlobal:
		return fmt.Sprintf("global:%s", key)
	case memory.ScopeLocal:
		return fmt.Sprintf("local:%s:%s", s.nodeID, key)
	case memory.ScopeRequest:
		return fmt.Sprintf("request:%s:%s", s.requestID, key)
	default:
		panic(fmt.Sprintf("unknown memory scope: %v", scope))
	}
}
