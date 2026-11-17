package transfer

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"slices"
	"sort"
	"sync"
	"time"
)

// TokenBytes is the entropy behind a token. 32 bytes is the margin that lets
// the token stand alone as the credential: an attacker who knows the URL
// shape still can't reach content without guessing 256 bits inside the
// grant's few-minute lifetime.
const TokenBytes = 32

// NewToken returns a new random token, for a GrantStore to keep a grant
// under.
func NewToken() (string, error) {
	b := make([]byte, TokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// MemGrantStore is an in-memory GrantStore, suitable for one node, where the
// same process issues the URL and serves it. Several nodes behind a load
// balancer need a shared store, since a token issued by one process is
// meaningless to the others.
//
// Expired grants are reclaimed on the next Issue rather than by a
// background sweeper. Issue is the only thing that grows the map, so it is
// the only moment reclaiming buys anything, and a store nobody is issuing
// against isn't accumulating garbage to collect.
type MemGrantStore struct {
	mu     sync.Mutex
	grants map[string]memGrant

	// order holds tokens by ascending deadline, so expiring is a walk
	// from the front that stops at the first live entry instead of a
	// scan of the whole map.
	order []string
}

var _ GrantStore = (*MemGrantStore)(nil)

type memGrant struct {
	grant    Grant
	deadline time.Time
}

func NewMemGrantStore() *MemGrantStore {
	return &MemGrantStore{grants: map[string]memGrant{}}
}

func (s *MemGrantStore) Issue(_ context.Context, grant Grant, ttl time.Duration) (string, time.Time, error) {
	token, err := NewToken()
	if err != nil {
		return "", time.Time{}, err
	}
	now := time.Now()
	expiresAt := now.Add(ttl)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(now)

	// A grant usually outlives every one before it, so this lands at the
	// end and the insert is an append. The search keeps order correct when
	// TTLs vary.
	at := sort.Search(len(s.order), func(i int) bool {
		return s.grants[s.order[i]].deadline.After(expiresAt)
	})
	s.order = slices.Insert(s.order, at, token)
	s.grants[token] = memGrant{grant: grant, deadline: expiresAt}
	return token, expiresAt, nil
}

func (s *MemGrantStore) Redeem(_ context.Context, token string) (Grant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.grants[token]
	// Checked here rather than relying on the sweep: a grant sits past its
	// deadline until the next Issue comes along, and honoring it in that
	// window would make the expiry a suggestion.
	if !ok || !held.deadline.After(time.Now()) {
		return Grant{}, false
	}
	return held.grant, true
}

// expireLocked drops every grant whose deadline has passed. order is
// sorted by deadline, so the walk stops at the first live entry.
func (s *MemGrantStore) expireLocked(now time.Time) {
	live := 0
	for live < len(s.order) && !s.grants[s.order[live]].deadline.After(now) {
		delete(s.grants, s.order[live])
		live++
	}
	s.order = slices.Delete(s.order, 0, live)
}
