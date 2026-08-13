package memory

import (
	"context"
	"errors"

	"github.com/partite-ai/mesh/pkg/serializable"
)

type Scope int

const (
	ScopeGlobal Scope = iota + 1
	ScopeLocal
	ScopeRequest
)

var ErrKeyNotFound = errors.New("memory: key not found")

type Store interface {
	Get(ctx context.Context, scope Scope, key string) (serializable.Value, error)
	Set(ctx context.Context, scope Scope, key string, value serializable.Value) error
	Clear(ctx context.Context, scope Scope, key string) error
}
