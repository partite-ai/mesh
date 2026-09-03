package changenotifier_test

import (
	"context"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/changenotifier"
)

type fakeWatcher struct {
	wake chan struct{}
}

func newFakeWatcher() *fakeWatcher {
	return &fakeWatcher{wake: make(chan struct{}, 1)}
}

func (f *fakeWatcher) Close() {}

func (f *fakeWatcher) Wait(ctx context.Context) error {
	select {
	case <-f.wake:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestPollReturnsImmediateResult(t *testing.T) {
	w := newFakeWatcher()
	got, err := changenotifier.Poll(context.Background(), w, func(ctx context.Context) (int, bool, error) {
		return 42, true, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 42 {
		t.Fatalf("got %d, want 42", got)
	}
}

func TestPollWaitsForWakeThenPollsAgain(t *testing.T) {
	w := newFakeWatcher()
	calls := 0
	go func() {
		time.Sleep(10 * time.Millisecond)
		w.wake <- struct{}{}
	}()
	got, err := changenotifier.Poll(context.Background(), w, func(ctx context.Context) (string, bool, error) {
		calls++
		if calls < 2 {
			return "", false, nil
		}
		return "done", true, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "done" || calls != 2 {
		t.Fatalf("got %q after %d calls, want \"done\" after 2", got, calls)
	}
}
