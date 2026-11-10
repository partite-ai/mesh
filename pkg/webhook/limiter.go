package webhook

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"
)

// The errors a Limiter refuses a call with.
var (
	// ErrTooManyRequests means the caller has reached its own limit. The
	// handler answers 429.
	ErrTooManyRequests = errors.New("too many webhook handler calls from this caller")

	// ErrNoCapacity means there is no room for a call from any caller. The
	// handler answers 503.
	ErrNoCapacity = errors.New("no capacity for another webhook handler call")
)

// A Limiter decides whether a handler call may run now.
type Limiter interface {
	// Acquire reserves bytes of memory for one call, until release is
	// called. It may wait for room, and returns ErrTooManyRequests or
	// ErrNoCapacity when the call may not run, or the error of ctx when ctx
	// ends first.
	Acquire(ctx context.Context, bytes int64) (release func(), err error)
}

// Defaults of a MemoryBudget.
const (
	// budgetWait is how long a call waits for room before it is refused.
	budgetWait = 2 * time.Second

	// budgetWaiting is how many calls may wait for room at once. A call that
	// finds that many waiting is refused at once, so the calls that wait, and
	// the bodies they read, stay bounded.
	budgetWaiting = 64
)

// A MemoryBudget is a Limiter that lets calls run while the memory they reserve
// fits in a budget. A call larger than the budget reserves all of it, and so
// runs alone. When there is no room, a call waits its turn for a short time,
// and is refused with ErrNoCapacity after that or when too many calls wait.
type MemoryBudget struct {
	size    int64
	space   *semaphore.Weighted
	waiting atomic.Int64
}

var _ Limiter = (*MemoryBudget)(nil)

// NewMemoryBudget returns a budget of budgetMB megabytes.
func NewMemoryBudget(budgetMB int) *MemoryBudget {
	size := int64(budgetMB) * 1024 * 1024
	return &MemoryBudget{size: size, space: semaphore.NewWeighted(size)}
}

func (b *MemoryBudget) Acquire(ctx context.Context, bytes int64) (func(), error) {
	bytes = min(max(bytes, 1), b.size)
	if b.space.TryAcquire(bytes) {
		return b.releaser(bytes), nil
	}
	if b.waiting.Add(1) > budgetWaiting {
		b.waiting.Add(-1)
		return nil, ErrNoCapacity
	}
	defer b.waiting.Add(-1)
	waitCtx, cancel := context.WithTimeout(ctx, budgetWait)
	defer cancel()
	if err := b.space.Acquire(waitCtx, bytes); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrNoCapacity
	}
	return b.releaser(bytes), nil
}

// releaser returns the func that gives back bytes. Calling it again does
// nothing.
func (b *MemoryBudget) releaser(bytes int64) func() {
	var once sync.Once
	return func() {
		once.Do(func() { b.space.Release(bytes) })
	}
}
