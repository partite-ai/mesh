package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// RelaySessionTokenPrefix marks a session token, so one can be recognised in a
// log without being resolved.
const RelaySessionTokenPrefix = "pts"

// RelaySession is one relay's registration: what it declared, who it is, and a
// lifetime.
//
// It is not the relay's identity. The tunnel key is presented once to create a
// session and never again, and the token that comes back authorizes polling, the
// event stream and closing that session — nothing else. It cannot create another
// session, which is what keeps a leaked token from outliving the credential it
// came from.
//
// A session outlives the relay that made it in one respect: the newest session on
// a subscription is what that subscription offers, and it keeps offering it after
// every relay has gone. That is what lets a call to an offline relay wait in the
// queue instead of failing.
type RelaySession struct {
	ID string

	// ConnectionID and SubscriptionID are what the tunnel key resolved to. A relay
	// names neither, so there is nothing here it chose.
	ConnectionID   string
	SubscriptionID string

	// Tools is what this relay declared it serves, and ToolHashes what those
	// definitions hash to, computed once when the session is created.
	//
	// A queued call carries the hash of the definition its arguments were built
	// from, and only a relay declaring that exact definition can claim it. The
	// hashes belong to the session rather than to the subscription because they
	// decide which messages this relay may be given, while the subscription holds
	// whichever declaration is newest.
	Tools      []*ToolDefinition
	ToolHashes []string

	// Capabilities are the names of the capabilities the relay's server
	// declared, sorted, such as resources. A request that is not a tool call,
	// such as a resources/read, goes only to a relay declaring the capability it
	// needs.
	Capabilities []string

	// TunnelKeyID and TunnelKeyLabel identify the credential in use, so an
	// operator can tell which relay this is and revoke exactly that one.
	// TunnelKeyID is also what revocation is checked against, and what decides
	// whether a relay handing up a previous token may replace that session.
	TunnelKeyID    string
	TunnelKeyLabel string

	// ClientName and ClientVersion are what the relay called itself, for an
	// operator reading a list of them. A relay need not say, and nothing routes on
	// the answer.
	ClientName    string
	ClientVersion string

	// RemoteAddr is the peer address of the request that created this session.
	// Behind a proxy it is the proxy, not the relay.
	RemoteAddr string

	// ForwardedFor is what a proxy said the relay's address was, if it said
	// anything. It is reported by the proxy and not verified, so it is offered
	// alongside RemoteAddr rather than in place of it.
	ForwardedFor string

	CreatedAt time.Time
}

// RelaySessionStore holds relay sessions: which relays are serving a
// subscription, what each declared, and what the last of them left behind.
//
// Sessions are runtime rather than configuration. They belong to the engine a
// relay polls, they are worth nothing once it has restarted, and they are never
// replicated to wherever configuration lives. A deployment whose relays may reach
// more than one engine needs an implementation those engines share.
//
// Registration and declaration are one thing here, deliberately. A session is
// exactly one attached relay, and the tools it declared are exactly what that
// relay may be given, so splitting them leaves two records of the same fact with
// two ideas about when the relay went away.
type RelaySessionStore interface {
	// CreateSession registers a relay and returns the token it presents.
	//
	// The caller fills in what the relay declared and what was observed about it;
	// the store fills in the id, what the key resolved to, and the time.
	//
	// It reports ErrTooManyRelaySessions when the subscription already has
	// MaxLiveRelaySessions live sessions. The session replacedSessionID names,
	// which the caller ends once this one exists, is not counted; it is empty
	// when the relay replaces nothing.
	CreateSession(ctx context.Context, key *TunnelKey, session *RelaySession, replacedSessionID string) (token string, err error)

	// ResolveSession authenticates a presented token and marks the session used,
	// which postpones its expiry. It reports ErrRelaySessionGone for anything it
	// will not accept, so a caller cannot tell a wrong secret from an expired
	// session.
	ResolveSession(ctx context.Context, id, secret string) (*RelaySession, error)

	// TouchSession postpones a session's expiry without resolving it again.
	//
	// This is what keeps a relay registered while it is too busy to poll: it has
	// nowhere to put a message, so it asks for none, and the heartbeats on its
	// event stream are the only thing saying it is still there.
	TouchSession(ctx context.Context, id string) error

	// EndSession ends a session now.
	EndSession(ctx context.Context, id string) error

	// Declaration returns what a subscription offers: the newest session on it,
	// which outlives every relay detaching. It waits for a first relay if none has
	// ever served this subscription.
	Declaration(ctx context.Context, connectionID, subscriptionID string) (*RelaySession, error)

	// PeekDeclaration is Declaration without the wait: nothing known reports nil.
	// A conversation matching several subscriptions peeks all of them before
	// deciding whether it has anything to wait for.
	PeekDeclaration(ctx context.Context, connectionID, subscriptionID string) (*RelaySession, error)

	// LiveSessions returns the relays serving a subscription right now, for
	// reporting rather than routing. It does not wait for one: nothing serving is
	// a normal state, and it is what tells an offline relay apart from a relay
	// that is here and cannot serve a call.
	LiveSessions(ctx context.Context, connectionID, subscriptionID string) ([]*RelaySession, error)
}

// MaxLiveRelaySessions is the most live sessions one subscription may have.
const MaxLiveRelaySessions = 64

// ErrTooManyRelaySessions reports a subscription that already has
// MaxLiveRelaySessions live sessions.
var ErrTooManyRelaySessions = errors.New("the subscription has too many relay sessions")

// ErrRelaySessionGone reports a session token the engine will not accept, because
// it is wrong, or because the session it named has ended.
var ErrRelaySessionGone = errors.New("the relay session is gone")

// DefaultSessionIdleTimeout is how long a session survives with nothing touching
// it.
//
// It is comfortably longer than both the heartbeat and the longest poll, so a
// relay doing either keeps its session without having to know this number exists.
// What it bounds is the relay that has gone away without saying so: its
// declaration stops being current once this elapses.
const DefaultSessionIdleTimeout = 2 * time.Minute

// MemRelaySessionStore holds relay sessions in memory, for an engine relays reach
// directly.
type MemRelaySessionStore struct {
	// idleTimeout is how long a session survives untouched. It is fixed when the
	// store is built rather than settable afterwards, because the expiry loop
	// reads it and a store that could be reconfigured underneath that loop would
	// be racing it.
	idleTimeout time.Duration

	mu sync.Mutex

	// sessions holds every live session, by id.
	sessions map[string]*memRelaySession

	// live indexes them by subscription.
	live map[subscriptionKey]map[string]*memRelaySession

	// declared is what each subscription offers. It is left alone when the last
	// session on a subscription ends, so an offline subscription still reports
	// the tools it last offered.
	declared map[subscriptionKey]*RelaySession

	waiters map[subscriptionKey]chan struct{}

	closed   chan struct{}
	stopOnce sync.Once
}

type subscriptionKey struct {
	connectionID   string
	subscriptionID string
}

type memRelaySession struct {
	session *RelaySession

	// secretHash is what a presented secret is compared against. Sessions are
	// short-lived and in memory, but a token is still a credential and a hash
	// costs nothing.
	secretHash [32]byte

	// deadline is when the session expires, given nothing touches it.
	deadline time.Time
}

// NewMemRelaySessionStore builds a store. A zero idleTimeout means
// DefaultSessionIdleTimeout.
func NewMemRelaySessionStore(idleTimeout time.Duration) *MemRelaySessionStore {
	if idleTimeout <= 0 {
		idleTimeout = DefaultSessionIdleTimeout
	}
	s := &MemRelaySessionStore{
		idleTimeout: idleTimeout,
		sessions:    make(map[string]*memRelaySession),
		live:        make(map[subscriptionKey]map[string]*memRelaySession),
		declared:    make(map[subscriptionKey]*RelaySession),
		waiters:     make(map[subscriptionKey]chan struct{}),
		closed:      make(chan struct{}),
	}
	go s.expire()
	return s
}

func (s *MemRelaySessionStore) CreateSession(_ context.Context, key *TunnelKey, session *RelaySession, replacedSessionID string) (string, error) {
	id, err := randomHex(16)
	if err != nil {
		return "", err
	}
	secret, err := GenerateRelaySessionSecret()
	if err != nil {
		return "", err
	}

	session.ID = id
	session.ConnectionID = key.ConnectionID
	session.SubscriptionID = key.SubscriptionID
	session.TunnelKeyID = key.ID
	session.TunnelKeyLabel = key.Label
	session.CreatedAt = time.Now()

	sk := subscriptionKey{key.ConnectionID, key.SubscriptionID}
	held := &memRelaySession{
		session:    session,
		secretHash: sha256.Sum256([]byte(secret)),
		deadline:   time.Now().Add(s.idleTimeout),
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	live := 0
	now := time.Now()
	for liveID, other := range s.live[sk] {
		if liveID != replacedSessionID && other.deadline.After(now) {
			live++
		}
	}
	if live >= MaxLiveRelaySessions {
		return "", ErrTooManyRelaySessions
	}

	s.sessions[id] = held
	if _, ok := s.live[sk]; !ok {
		s.live[sk] = make(map[string]*memRelaySession)
	}
	s.live[sk][id] = held
	s.redeclareLocked(sk)

	if waiter, ok := s.waiters[sk]; ok {
		close(waiter)
		delete(s.waiters, sk)
	}

	return FormatRelaySessionToken(id, secret), nil
}

func (s *MemRelaySessionStore) ResolveSession(_ context.Context, id, secret string) (*RelaySession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	held, ok := s.sessions[id]
	if !ok {
		return nil, ErrRelaySessionGone
	}
	presented := sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(held.secretHash[:], presented[:]) != 1 {
		return nil, ErrRelaySessionGone
	}

	// Polling is what says a relay is still here, so resolving postpones the
	// expiry.
	held.deadline = time.Now().Add(s.idleTimeout)
	return held.session, nil
}

func (s *MemRelaySessionStore) TouchSession(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	held, ok := s.sessions[id]
	if !ok {
		return ErrRelaySessionGone
	}
	held.deadline = time.Now().Add(s.idleTimeout)
	return nil
}

func (s *MemRelaySessionStore) EndSession(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endLocked(id)
	return nil
}

func (s *MemRelaySessionStore) endLocked(id string) {
	held, ok := s.sessions[id]
	if !ok {
		return
	}
	sk := subscriptionKey{held.session.ConnectionID, held.session.SubscriptionID}

	delete(s.sessions, id)
	delete(s.live[sk], id)
	if len(s.live[sk]) == 0 {
		delete(s.live, sk)
	}
	s.redeclareLocked(sk)
}

func (s *MemRelaySessionStore) Declaration(ctx context.Context, connectionID, subscriptionID string) (*RelaySession, error) {
	sk := subscriptionKey{connectionID, subscriptionID}

	s.mu.Lock()
	if declared, ok := s.declared[sk]; ok {
		s.mu.Unlock()
		return declared, nil
	}

	// Nothing has ever served this subscription, so wait for a first relay rather
	// than reporting that the tool does not exist.
	waiter, ok := s.waiters[sk]
	if !ok {
		waiter = make(chan struct{})
		s.waiters[sk] = waiter
	}
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-waiter:
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.declared[sk], nil
}

func (s *MemRelaySessionStore) PeekDeclaration(_ context.Context, connectionID, subscriptionID string) (*RelaySession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.declared[subscriptionKey{connectionID, subscriptionID}], nil
}

func (s *MemRelaySessionStore) LiveSessions(_ context.Context, connectionID, subscriptionID string) ([]*RelaySession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sk := subscriptionKey{connectionID, subscriptionID}
	sessions := make([]*RelaySession, 0, len(s.live[sk]))
	for _, held := range s.live[sk] {
		sessions = append(sessions, held.session)
	}

	// A map has no order, and a caller showing a list wants a stable one.
	slices.SortFunc(sessions, func(a, b *RelaySession) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return sessions, nil
}

// redeclareLocked refreshes what a subscription offers: the newest session on it.
//
// Several relays may serve one subscription, and what it offers is the newest of
// their declarations rather than a merge of them. Merging existed to stop a call
// reaching a relay that could not serve it, and routing does that properly now: a
// call carries the hash of the definition it was built from, and only a relay
// declaring that hash can claim it.
//
// When the last session ends this leaves what was there, so an offline
// subscription still reports the tools it last offered.
func (s *MemRelaySessionStore) redeclareLocked(sk subscriptionKey) {
	var newest *RelaySession
	for _, held := range s.live[sk] {
		if newest == nil || held.session.CreatedAt.After(newest.CreatedAt) {
			newest = held.session
		}
	}
	if newest != nil {
		s.declared[sk] = newest
	}
}

// Close stops the expiry loop. Sessions are worth nothing without the engine
// holding them, so nothing is ended on the way out.
func (s *MemRelaySessionStore) Close() {
	s.stopOnce.Do(func() { close(s.closed) })
}

// expire ends sessions nothing has touched.
//
// There is no event to do this on: a relay that crashes never deletes its
// session, its polls and heartbeats simply stop. The interval is a quarter of the
// timeout, so a session is reported gone within a quarter of it either way.
func (s *MemRelaySessionStore) expire() {
	t := time.NewTicker(max(s.idleTimeout/4, time.Millisecond))
	defer t.Stop()
	for {
		select {
		case <-s.closed:
			return
		case now := <-t.C:
			s.mu.Lock()
			var stale []string
			for id, held := range s.sessions {
				if held.deadline.Before(now) {
					stale = append(stale, id)
				}
			}
			for _, id := range stale {
				s.endLocked(id)
			}
			s.mu.Unlock()
		}
	}
}

var _ RelaySessionStore = (*MemRelaySessionStore)(nil)

// FormatRelaySessionToken renders the token a relay presents.
func FormatRelaySessionToken(id, secret string) string {
	return RelaySessionTokenPrefix + "_" + id + "_" + secret
}

// ParseRelaySessionToken splits a presented token into its id and secret.
func ParseRelaySessionToken(token string) (id, secret string, err error) {
	id, secret, ok := parsePrefixedCredential(RelaySessionTokenPrefix, token)
	if !ok {
		return "", "", ErrRelaySessionGone
	}
	return id, secret, nil
}

// GenerateRelaySessionSecret mints the secret half of a session token.
func GenerateRelaySessionSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
