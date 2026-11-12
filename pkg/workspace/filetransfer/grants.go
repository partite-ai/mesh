package filetransfer

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"io/fs"
	"path"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	fstransfer "github.com/partite-ai/mesh/pkg/filestore/filetransfer"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/workspace"
)

// tokenBytes is the entropy behind a fallback download token. 32 bytes
// is the margin that lets the token stand alone as the credential: an
// attacker who knows the URL shape still can't reach a file without
// guessing 256 bits inside the grant's few-minute lifetime.
const tokenBytes = 32

// Grant is what a download or upload token redeems to: the coordinates
// needed to open one workspace file, or to make it. The grant records where the file lives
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

	// Upload is set for a grant that makes the file rather than reads it.
	// An upload grant is never redeemed for a download, nor a download
	// grant for an upload.
	Upload bool `json:"upload,omitempty"`
}

// GrantStore issues download grants and redeems them back into open
// workspace files. Implementations must mint tokens an attacker cannot
// guess and must stop honoring a grant once its TTL has elapsed.
//
// Redeeming is part of the store rather than a layer above it because
// what a token has to be resolved under varies with where the grants
// live: a cloud store records the organization a link was issued for and
// re-establishes it, since the request that redeems a link authenticates
// as nobody. Implementations do that, then hand the grant to OpenDownloadGrant.
//
// Redemption is deliberately not single-use: a download process may
// retry a dropped transfer or issue several ranged requests against one
// URL. Expiry, not a use count, is what bounds a link.
type GrantStore interface {
	// Issue records grant and returns the token that redeems it.
	Issue(ctx context.Context, grant Grant, ttl time.Duration) (token string, expiresAt time.Time, err error)

	// DownloadGrantStore contributes RedeemDownload, which the download handler calls
	// with nothing but the token from the URL.
	fstransfer.DownloadGrantStore

	// UploadGrantStore contributes RedeemUpload, which the upload handler calls
	// with nothing but the token from the URL.
	fstransfer.UploadGrantStore
}

// OpenDownloadGrant opens the workspace file grant names. Store implementations
// call it from RedeemDownload once they've resolved a token and put the context
// in whatever state the lookup needs.
//
// It reports false rather than an error because the download handler
// renders every failure the same way — as a 404 — so the detail is
// logged here instead.
func OpenDownloadGrant(ctx context.Context, db *tx.DB, registry *workspace.Registry, grant Grant) (fs.File, bool) {
	// The row lookup needs a transaction; streaming does not, and
	// holding a pool connection for the length of a transfer would be a
	// good way to exhaust the pool. So the transaction covers opening
	// the file and nothing more — the fs.File outlives it.
	f, err := tx.DoTx(ctx, db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (fs.File, error) {
		wsp, err := registry.Load(ctx, grant.WorkspaceID)
		if err != nil {
			return nil, err
		}

		wsFS, err := wsp.FS(ctx, workspace.AccessContext{ConversationID: grant.ConversationID})
		if err != nil {
			return nil, err
		}
		// The file stays usable once the store is closed.
		defer wsFS.Close()

		return wsFS.Open(grant.Path)
	})
	if err != nil {
		log.Error(ctx, "workspace file download: failed to open file", "workspaceID", grant.WorkspaceID, "error", err)
		return nil, false
	}

	return f, true
}

// OpenUploadGrant opens the folder an upload grant makes its file in, and
// returns it with the file's name. Store implementations call it from
// RedeemUpload as they call OpenDownloadGrant from RedeemDownload.
func OpenUploadGrant(ctx context.Context, db *tx.DB, registry *workspace.Registry, grant Grant) (fs.File, string, bool) {
	dir, ok := OpenDownloadGrant(ctx, db, registry, Grant{
		WorkspaceID:    grant.WorkspaceID,
		ConversationID: grant.ConversationID,
		Path:           path.Dir(grant.Path),
	})
	if !ok {
		return nil, "", false
	}
	return dir, path.Base(grant.Path), true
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
	db       *tx.DB
	registry *workspace.Registry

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

func NewMemGrantStore(db *tx.DB, registry *workspace.Registry) *MemGrantStore {
	return &MemGrantStore{
		db:       db,
		registry: registry,
		grants:   make(map[string]grantState),
	}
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

func (s *MemGrantStore) RedeemDownload(ctx context.Context, token string) (fs.File, bool) {
	grant, ok := s.lookup(token)
	if !ok || grant.Upload {
		return nil, false
	}
	return OpenDownloadGrant(ctx, s.db, s.registry, grant)
}

func (s *MemGrantStore) RedeemUpload(ctx context.Context, token string) (fs.File, string, bool) {
	grant, ok := s.lookup(token)
	if !ok || !grant.Upload {
		return nil, "", false
	}
	return OpenUploadGrant(ctx, s.db, s.registry, grant)
}

// lookup returns the live grant token names, if there is one. It is
// separate from redeeming so the lock is released before any file IO.
func (s *MemGrantStore) lookup(token string) (Grant, bool) {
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
