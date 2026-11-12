package filetransfer

import (
	"context"
	"testing"
	"time"
)

// newTestStore builds a store with no way to open files. These tests
// only exercise issuing and expiry, which never reach the workspace.
func newTestStore() *MemGrantStore {
	return NewMemGrantStore(nil, nil)
}

// held reports what the store is actually keeping, across both the map
// and the ordered list — a grant left in either one is a grant that
// wasn't reclaimed.
func (s *MemGrantStore) held(t *testing.T) int {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.grants) != len(s.order) {
		t.Fatalf("map holds %d grants but order holds %d; they have drifted apart", len(s.grants), len(s.order))
	}
	return len(s.grants)
}

// TestExpiredGrantsReclaimedOnIssue covers what the store gives up by
// not running a background sweeper: nothing accumulates, because the one
// operation that grows it also drains it.
func TestExpiredGrantsReclaimedOnIssue(t *testing.T) {
	ctx := context.Background()
	store := newTestStore()

	shortLived := make([]string, 0, 16)
	for range 16 {
		token, _, err := store.Issue(ctx, Grant{Path: "notes.txt"}, time.Millisecond)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}
		shortLived = append(shortLived, token)
	}
	longLived, _, err := store.Issue(ctx, Grant{Path: "keep.txt"}, time.Hour)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if n := store.held(t); n != 17 {
		t.Fatalf("%d grants held before expiry, want 17", n)
	}

	time.Sleep(5 * time.Millisecond)

	// This Issue is what does the reclaiming.
	if _, _, err := store.Issue(ctx, Grant{Path: "trigger.txt"}, time.Hour); err != nil {
		t.Fatalf("Issue: %v", err)
	}

	if n := store.held(t); n != 2 {
		t.Fatalf("%d grants held, want 2 — the 16 expired ones should be gone", n)
	}
	for _, token := range shortLived {
		if _, ok := store.lookup(token); ok {
			t.Fatal("an expired token still resolves")
		}
	}
	if _, ok := store.lookup(longLived); !ok {
		t.Fatal("the live token was swept along with the expired ones")
	}
}

// TestExpiryHoldsBeforeAnySweep checks the deadline is enforced on
// redemption too. With no later Issue the expired grant is still sitting
// in the map, and honoring it would make the TTL advisory.
func TestExpiryHoldsBeforeAnySweep(t *testing.T) {
	ctx := context.Background()
	store := newTestStore()

	token, _, err := store.Issue(ctx, Grant{Path: "notes.txt"}, time.Millisecond)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	time.Sleep(5 * time.Millisecond)

	if n := store.held(t); n != 1 {
		t.Fatalf("%d grants held, want the expired one still present", n)
	}
	if _, ok := store.lookup(token); ok {
		t.Fatal("an expired token resolved because nothing had swept it yet")
	}
}

// TestOutOfOrderTTLsExpireIndependently checks order really is sorted by
// deadline rather than by insertion, so a long-lived grant issued first
// neither halts the walk early nor gets dropped alongside a short-lived
// one issued after it.
func TestOutOfOrderTTLsExpireIndependently(t *testing.T) {
	ctx := context.Background()
	store := newTestStore()

	long, _, err := store.Issue(ctx, Grant{Path: "keep.txt"}, time.Hour)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	short, _, err := store.Issue(ctx, Grant{Path: "go.txt"}, time.Millisecond)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	// The short TTL was issued second but expires first, so it has to
	// sort ahead of the long one.
	store.mu.Lock()
	first := store.order[0]
	store.mu.Unlock()
	if first != short {
		t.Fatal("order is by insertion, not by deadline")
	}

	time.Sleep(5 * time.Millisecond)

	if _, _, err := store.Issue(ctx, Grant{Path: "trigger.txt"}, time.Hour); err != nil {
		t.Fatalf("Issue: %v", err)
	}

	if _, ok := store.lookup(short); ok {
		t.Fatal("the short-lived grant survived because a longer one preceded it")
	}
	if _, ok := store.lookup(long); !ok {
		t.Fatal("the long-lived grant was swept")
	}
	if n := store.held(t); n != 2 {
		t.Fatalf("%d grants held, want 2", n)
	}
}
