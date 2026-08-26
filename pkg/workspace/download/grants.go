package download

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// tokenBytes is the entropy behind a fallback download token. 32 bytes
// is the margin that lets the token stand alone as the credential: an
// attacker who knows the URL shape still can't reach a file without
// guessing 256 bits inside the grant's few-minute lifetime.
const tokenBytes = 32

// Grant is what a download token redeems to: the coordinates needed to
// re-open one workspace file. The grant records where the file lives
// rather than holding it open, so a link nobody ever fetches costs a map
// entry instead of a file descriptor.
//
// A Grant is itself the authorization. Nothing about the client that
// redeems it is checked — that is the point, since the redeeming process
// shares no credentials with the one that asked for the link.
type Grant struct {
	WorkspaceID configuration.WorkspaceID `json:"workspaceID"`

	// ConversationID is empty for a globally scoped workspace and
	// required for a conversation-scoped one.
	ConversationID string `json:"conversationID,omitempty"`

	// Path locates the file within the workspace's fs.FS. It is an
	// fs.ValidPath, so it can never climb out of the workspace root.
	Path string `json:"path"`
}

// GrantStore is where issued grants live between the GraphQL call that
// mints a link and the HTTP request that redeems it. Implementations
// must mint tokens an attacker cannot guess and must stop honoring a
// grant once its TTL has elapsed.
//
// It stores grants; it does not open files. Resolver is what turns a
// looked-up grant into the fs.File the download handler streams.
//
// Lookup is deliberately not single-use: a download process may retry a
// dropped transfer or issue several ranged requests against one URL.
// Expiry, not a use count, is what bounds a link.
type GrantStore interface {
	Issue(ctx context.Context, grant Grant, ttl time.Duration) (token string, expiresAt time.Time, err error)
	Lookup(ctx context.Context, token string) (Grant, bool)
}

// MemGrantStore is an in-memory GrantStore, suitable for single-node
// deployments where the same process issues the link and serves the
// bytes. A deployment that fronts several mesh processes with a load
// balancer needs a shared store, since a token issued by one process is
// meaningless to the others.
//
// Expired grants are reclaimed on the next Issue rather than by a
// background sweeper. Issue is the only thing that grows the map, so it
// is the only moment reclaiming buys anything, and a store nobody is
// issuing against isn't accumulating garbage to collect.
type MemGrantStore struct {
	mu     sync.Mutex
	grants map[string]grantState

	// order holds tokens by ascending deadline, so expiring is a walk
	// from the front that stops at the first live entry instead of a
	// scan of the whole map.
	order []string
}

var _ GrantStore = (*MemGrantStore)(nil)

type grantState struct {
	grant    Grant
	deadline time.Time
}

func NewMemGrantStore() *MemGrantStore {
	return &MemGrantStore{grants: make(map[string]grantState)}
}

func (s *MemGrantStore) Issue(ctx context.Context, grant Grant, ttl time.Duration) (string, time.Time, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)

	now := time.Now()
	expiresAt := now.Add(ttl)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.expireLocked(now)

	// With a single configured TTL every new grant outlives every
	// existing one, so this lands at the end and the insert is an
	// append. The search is what keeps order correct if TTLs ever vary.
	at := sort.Search(len(s.order), func(i int) bool {
		return s.grants[s.order[i]].deadline.After(expiresAt)
	})
	s.order = slices.Insert(s.order, at, token)
	s.grants[token] = grantState{grant: grant, deadline: expiresAt}

	return token, expiresAt, nil
}

func (s *MemGrantStore) Lookup(ctx context.Context, token string) (Grant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, ok := s.grants[token]
	if !ok {
		return Grant{}, false
	}

	// Checked here rather than relying on the sweep: a grant sits past
	// its deadline until the next Issue comes along, and honoring it in
	// that window would make the expiry a suggestion.
	if !st.deadline.After(time.Now()) {
		return Grant{}, false
	}

	return st.grant, true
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
