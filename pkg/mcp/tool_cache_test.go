package mcp

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestToolCacheCoalescesConcurrentFetches(t *testing.T) {
	var cache toolCache
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	want := []*ToolDefinition{{Name: "search"}}

	const callers = 20
	var wg sync.WaitGroup
	results := make([][]*ToolDefinition, callers)
	errs := make([]error, callers)

	for i := range callers {
		wg.Go(func() {
			results[i], errs[i] = cache.getToolsVia(context.Background(), func(context.Context) ([]*ToolDefinition, error) {
				if calls.Add(1) == 1 {
					close(started)
				}
				<-release
				return want, nil
			})
		})
	}

	<-started
	// Give sibling goroutines time to enter getToolsVia while fetch is in flight.
	time.Sleep(25 * time.Millisecond)
	close(release)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("fetch called %d times, want 1", got)
	}
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d failed: %v", i, errs[i])
		}
		if len(results[i]) != 1 || results[i][0].Name != "search" {
			t.Fatalf("caller %d got %+v, want %+v", i, results[i], want)
		}
	}
}

func TestToolCacheCancellingOneWaiterDoesNotAbortOthers(t *testing.T) {
	var cache toolCache
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	want := []*ToolDefinition{{Name: "echo"}}

	ctx1, cancel1 := context.WithCancel(context.Background())
	errCh1 := make(chan error, 1)
	go func() {
		_, err := cache.getToolsVia(ctx1, func(ctx context.Context) ([]*ToolDefinition, error) {
			calls.Add(1)
			close(started)
			select {
			case <-release:
				return want, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		errCh1 <- err
	}()

	<-started
	resCh2 := make(chan []*ToolDefinition, 1)
	errCh2 := make(chan error, 1)
	go func() {
		tools, err := cache.getToolsVia(context.Background(), func(context.Context) ([]*ToolDefinition, error) {
			calls.Add(1)
			return want, nil
		})
		resCh2 <- tools
		errCh2 <- err
	}()

	// Wait until the second caller is blocked on the shared in-flight fetch.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cache.mu.Lock()
		waiters := 0
		if cache.inFlight != nil {
			waiters = cache.inFlight.waiters
		}
		cache.mu.Unlock()
		if waiters == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel1()
	if err := <-errCh1; !errors.Is(err, context.Canceled) {
		t.Fatalf("caller 1 err = %v, want context.Canceled", err)
	}

	close(release)
	if err := <-errCh2; err != nil {
		t.Fatalf("caller 2 failed after caller 1 cancelled: %v", err)
	}
	if tools := <-resCh2; len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("caller 2 got %+v, want %+v", tools, want)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("fetch called %d times, want 1", got)
	}
}

func TestToolCacheCancellingAllWaitersCancelsFetch(t *testing.T) {
	var cache toolCache
	fetchCancelled := make(chan struct{})
	started := make(chan struct{})

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := cache.getToolsVia(ctx, func(fetchCtx context.Context) ([]*ToolDefinition, error) {
			close(started)
			<-fetchCtx.Done()
			close(fetchCancelled)
			return nil, fetchCtx.Err()
		})
		errCh <- err
	}()

	<-started
	cancel()

	select {
	case <-fetchCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("fetch context was not cancelled when the sole waiter cancelled")
	}
	if err := <-errCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}

	// A subsequent caller starts a fresh fetch and succeeds.
	tools, err := cache.getToolsVia(context.Background(), func(context.Context) ([]*ToolDefinition, error) {
		return []*ToolDefinition{{Name: "recovered"}}, nil
	})
	if err != nil {
		t.Fatalf("recovery fetch failed: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "recovered" {
		t.Fatalf("got %+v, want recovered", tools)
	}
}

func TestToolCacheInvalidationMidFlightStartsFreshGenerationForNewCallers(t *testing.T) {
	var cache toolCache
	gen0Started := make(chan struct{})
	gen0Release := make(chan struct{})
	var calls atomic.Int32

	gen0Done := make(chan []*ToolDefinition, 1)
	go func() {
		tools, err := cache.getToolsVia(context.Background(), func(context.Context) ([]*ToolDefinition, error) {
			calls.Add(1)
			close(gen0Started)
			<-gen0Release
			return []*ToolDefinition{{Name: "stale"}}, nil
		})
		if err != nil {
			t.Errorf("gen0 fetch failed: %v", err)
		}
		gen0Done <- tools
	}()

	<-gen0Started
	cache.resetTools()

	// Caller arriving after resetTools must not join the stale gen0 flight.
	gen1Tools, err := cache.getToolsVia(context.Background(), func(context.Context) ([]*ToolDefinition, error) {
		calls.Add(1)
		return []*ToolDefinition{{Name: "fresh"}}, nil
	})
	if err != nil {
		t.Fatalf("gen1 fetch failed: %v", err)
	}
	if len(gen1Tools) != 1 || gen1Tools[0].Name != "fresh" {
		t.Fatalf("gen1 got %+v, want fresh", gen1Tools)
	}

	close(gen0Release)
	if stale := <-gen0Done; len(stale) != 1 || stale[0].Name != "stale" {
		t.Fatalf("gen0 caller got %+v, want stale", stale)
	}

	// Cache must keep the gen1 result, not be overwritten by gen0 finishing last.
	cached, err := cache.getToolsVia(context.Background(), func(context.Context) ([]*ToolDefinition, error) {
		calls.Add(1)
		return []*ToolDefinition{{Name: "unexpected"}}, nil
	})
	if err != nil {
		t.Fatalf("cached fetch failed: %v", err)
	}
	if len(cached) != 1 || cached[0].Name != "fresh" {
		t.Fatalf("cached got %+v, want fresh", cached)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("fetch called %d times, want 2", got)
	}
}
