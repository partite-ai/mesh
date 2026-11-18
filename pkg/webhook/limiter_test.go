package webhook

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

const megabyte = 1024 * 1024

func acquire(t *testing.T, l Limiter, bytes int64) func() {
	t.Helper()
	release, err := l.Acquire(t.Context(), bytes)
	if err != nil {
		t.Fatalf("Acquire(%d) = %v", bytes, err)
	}
	return release
}

// A call that does not fit waits for room, and runs once a call before it
// gives its memory back.
func TestACallWaitsForRoomInTheBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budget := NewMemoryBudget(4)
		first := acquire(t, budget, 3*megabyte)

		got := make(chan error, 1)
		go func() {
			release, err := budget.Acquire(t.Context(), 2*megabyte)
			if err == nil {
				release()
			}
			got <- err
		}()
		synctest.Wait()
		select {
		case err := <-got:
			t.Fatalf("the second call did not wait: %v", err)
		default:
		}

		first()
		if err := <-got; err != nil {
			t.Errorf("the second call = %v, want it to run once there was room", err)
		}
	})
}

// A call that waits too long for room is refused.
func TestACallThatWaitsTooLongIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budget := NewMemoryBudget(4)
		defer acquire(t, budget, 4*megabyte)()

		start := time.Now()
		_, err := budget.Acquire(t.Context(), megabyte)
		if !errors.Is(err, ErrNoCapacity) {
			t.Fatalf("Acquire = %v, want ErrNoCapacity", err)
		}
		if waited := time.Since(start); waited != budgetWait {
			t.Errorf("the call waited %v, want %v", waited, budgetWait)
		}
	})
}

// A call that finds the most calls already waiting is refused at once.
func TestACallIsRefusedWhenTooManyWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budget := NewMemoryBudget(4)
		release := acquire(t, budget, 4*megabyte)

		var waiters sync.WaitGroup
		for range budgetWaiting {
			waiters.Go(func() {
				if release, err := budget.Acquire(t.Context(), megabyte); err == nil {
					release()
				}
			})
		}
		synctest.Wait()

		start := time.Now()
		if _, err := budget.Acquire(t.Context(), megabyte); !errors.Is(err, ErrNoCapacity) {
			t.Errorf("Acquire = %v, want ErrNoCapacity", err)
		}
		if time.Since(start) != 0 {
			t.Errorf("the call waited, want it refused at once")
		}
		release()
		waiters.Wait()
	})
}

// A call larger than the budget runs, alone.
func TestACallLargerThanTheBudgetRunsAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budget := NewMemoryBudget(4)
		release := acquire(t, budget, 1<<40)
		if _, err := budget.Acquire(t.Context(), 1); !errors.Is(err, ErrNoCapacity) {
			t.Errorf("a call beside it = %v, want ErrNoCapacity", err)
		}
		release()
		acquire(t, budget, 1)()
	})
}

// refusingLimiter refuses every call with err, and records what was asked.
type refusingLimiter struct {
	err   error
	asked []int64
}

func (l *refusingLimiter) Acquire(_ context.Context, bytes int64) (func(), error) {
	l.asked = append(l.asked, bytes)
	return nil, l.err
}

// A refused call runs no handler. It is answered 429 when the caller reached
// its own limit and 503 when there is no room, and both ask the sender to
// retry. Before any instance was made its size is unknown, so the call asks
// for all the memory there is.
func TestARefusedCallIsAnsweredWithoutRunningTheHandler(t *testing.T) {
	rt := newTestRuntime(t)
	for _, refusal := range []struct {
		err    error
		status int
	}{
		{ErrTooManyRequests, http.StatusTooManyRequests},
		{ErrNoCapacity, http.StatusServiceUnavailable},
	} {
		limiter := &refusingLimiter{err: refusal.err}
		code := []byte(`export function handle(request) {}`)
		rh := rt.NewRequestHandler(&HandlerCode{
			Type:       configuration.WebhookHandlerTypeJavaScript,
			OpenCode:   codeOpener(code),
			CodeSHA256: codeSHA256(code),
		}, limiter, nil)
		rec, input := serve(t, rh, `{}`, nil)
		if rec.Code != refusal.status || rec.Header().Get("Retry-After") == "" {
			t.Errorf("%v: status %d, Retry-After %q; want %d and a Retry-After", refusal.err, rec.Code, rec.Header().Get("Retry-After"), refusal.status)
		}
		if input != nil {
			t.Errorf("%v: the mesh was called", refusal.err)
		}
		if len(limiter.asked) != 1 || limiter.asked[0] != math.MaxInt64 {
			t.Errorf("%v: the call asked for %v, want all the memory there is", refusal.err, limiter.asked)
		}
	}
}

// A JavaScript call asks for the memory of one instance of the runtime, which
// is known once an instance was made.
func TestAJavaScriptCallAsksForTheMemoryOfAnInstance(t *testing.T) {
	rt := newTestRuntime(t)
	serve(t, newJavaScriptHandler(rt, `export function handle(request) {}`), `{}`, nil)

	limiter := &refusingLimiter{err: ErrNoCapacity}
	code := `export function handle(request) {}`
	rh := rt.NewRequestHandler(&HandlerCode{Type: configuration.WebhookHandlerTypeJavaScript, OpenCode: codeOpener([]byte(code)), CodeSHA256: codeSHA256([]byte(code))}, limiter, nil)
	serve(t, rh, `{}`, nil)
	if len(limiter.asked) != 1 || limiter.asked[0] != int64(len(onlyIdleInstance(t, rt.js).memory.buf)) {
		t.Errorf("the call asked for %v, want the memory of one instance", limiter.asked)
	}
}
