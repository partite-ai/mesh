package transfer

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// kept reports what the store is keeping, across both the map and the
// ordered list — a grant left in either one is a grant that wasn't
// reclaimed.
func (s *MemGrantStore) kept(t *testing.T) int {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.grants) != len(s.order) {
		t.Fatalf("map holds %d grants but order holds %d; they have drifted apart", len(s.grants), len(s.order))
	}
	return len(s.grants)
}

func redeemable(s *MemGrantStore, token string) bool {
	_, ok := s.Redeem(context.Background(), token)
	return ok
}

// What the store gives up by not running a background sweeper: nothing
// accumulates, because the one operation that grows it also drains it.
func TestExpiredGrantsAreReclaimedOnIssue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		store := NewMemGrantStore()
		var shortLived []string
		for range 16 {
			token, _, err := store.Issue(ctx, Grant{Store: "s"}, time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			shortLived = append(shortLived, token)
		}
		longLived, _, err := store.Issue(ctx, Grant{Store: "s"}, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if n := store.kept(t); n != 17 {
			t.Fatalf("%d grants kept before expiry, want 17", n)
		}

		time.Sleep(5 * time.Millisecond)
		// This Issue is what does the reclaiming.
		if _, _, err := store.Issue(ctx, Grant{Store: "s"}, time.Hour); err != nil {
			t.Fatal(err)
		}
		if n := store.kept(t); n != 2 {
			t.Fatalf("%d grants kept, want 2 — the 16 expired ones should be gone", n)
		}
		for _, token := range shortLived {
			if redeemable(store, token) {
				t.Fatal("an expired token still redeems")
			}
		}
		if !redeemable(store, longLived) {
			t.Fatal("the live token was swept along with the expired ones")
		}
	})
}

// The deadline holds on redemption too. With no later Issue the expired
// grant is still in the map, and honoring it would make the TTL advisory.
func TestExpiryHoldsBeforeAnySweep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := NewMemGrantStore()
		token, _, err := store.Issue(t.Context(), Grant{Store: "s"}, time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
		if n := store.kept(t); n != 1 {
			t.Fatalf("%d grants kept, want the expired one still present", n)
		}
		if redeemable(store, token) {
			t.Fatal("an expired token redeemed because nothing had swept it yet")
		}
	})
}

// order is sorted by deadline rather than by insertion, so a long-lived grant
// issued first neither halts the walk early nor gets dropped alongside a
// short-lived one issued after it.
func TestOutOfOrderTTLsExpireIndependently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		store := NewMemGrantStore()
		long, _, err := store.Issue(ctx, Grant{Store: "s"}, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		short, _, err := store.Issue(ctx, Grant{Store: "s"}, time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		store.mu.Lock()
		first := store.order[0]
		store.mu.Unlock()
		if first != short {
			t.Fatal("order is by insertion, not by deadline")
		}

		time.Sleep(5 * time.Millisecond)
		if _, _, err := store.Issue(ctx, Grant{Store: "s"}, time.Hour); err != nil {
			t.Fatal(err)
		}
		if redeemable(store, short) {
			t.Fatal("the short-lived grant survived because a longer one preceded it")
		}
		if !redeemable(store, long) {
			t.Fatal("the long-lived grant was swept")
		}
		if n := store.kept(t); n != 2 {
			t.Fatalf("%d grants kept, want 2", n)
		}
	})
}

// Tokens carry real entropy and never repeat, since the token is the only
// credential a URL carries.
func TestTokensAreUnguessable(t *testing.T) {
	store := NewMemGrantStore()
	seen := make(map[string]struct{}, 512)
	for range 512 {
		token, _, err := store.Issue(t.Context(), Grant{Store: "s"}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if len(token) < 40 {
			t.Fatalf("token %q is only %d chars; too little entropy to stand alone", token, len(token))
		}
		if _, dup := seen[token]; dup {
			t.Fatalf("token %q issued twice", token)
		}
		seen[token] = struct{}{}
	}
}
