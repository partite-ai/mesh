package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// McpTunnelKeyStore validates relay credentials against the configuration
// server.
//
// A relay attaches to the engine, because the engine holds the queue its work is
// waiting in, but the credentials it attaches with are configuration and live
// wherever configuration lives. So the engine validates rather than replicates:
// it sends what the relay presented and is told what it resolved to. It never
// receives a key, a hash, or a list of either, so a runtime node that is
// compromised leaks nothing that lets it mint or verify a credential of its own.
type McpTunnelKeyStore struct {
	rsc *remoteStoreClient

	// validity caches the revocation check, which the dispatch loop asks once per
	// turn. Without it a busy stream costs a round trip per delivered message.
	mu       sync.Mutex
	validity map[string]cachedValidity
}

type cachedValidity struct {
	valid   bool
	checked time.Time
}

// validityTTL bounds how stale the revocation check may be.
//
// Revocation is documented to land within one keep-alive interval, which is
// thirty seconds, so a few seconds of cache is well inside what a relay is
// promised while removing the per-message round trip.
const validityTTL = 5 * time.Second

func NewMcpTunnelKeyStore(serverURL *url.URL, apiToken string) *McpTunnelKeyStore {
	return &McpTunnelKeyStore{
		rsc: &remoteStoreClient{
			baseURL:  serverURL,
			apiToken: apiToken,
		},
		validity: make(map[string]cachedValidity),
	}
}

// ResolveTunnelKey asks the configuration server to check a presented credential.
func (s *McpTunnelKeyStore) ResolveTunnelKey(ctx context.Context, kid, secret string) (*mcp.TunnelKey, error) {
	var resolved remotestore.TunnelKey
	err := s.rsc.Post(ctx, requestInfo{
		Path:   "/tunnelkeys/resolve",
		Target: &resolved,
	}, remotestore.TunnelKeyPresentation{KeyID: kid, Secret: secret})
	// The server refuses a credential it will not accept with 401, the same
	// for a wrong secret, a revoked key and an unknown one, so that a caller
	// cannot tell them apart. Any other failure is the check not being made,
	// such as the server being unreachable, and is not a verdict on the key.
	if status := (*statusError)(nil); errors.As(err, &status) && status.code == http.StatusUnauthorized {
		return nil, mcp.ErrTunnelKeyInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("check the tunnel key with the configuration server: %w", err)
	}

	return &mcp.TunnelKey{
		ID:             resolved.ID,
		ConnectionID:   resolved.ConnectionID,
		SubscriptionID: resolved.SubscriptionID,
		Label:          resolved.Label,
	}, nil
}

// IsTunnelKeyValid reports whether an already-resolved key is still usable.
//
// It needs no secret: the secret was checked once, when the relay attached, and
// this is the revocation check the dispatch loop runs before handing over a
// message.
func (s *McpTunnelKeyStore) IsTunnelKeyValid(ctx context.Context, keyID string) (bool, error) {
	if valid, ok := s.cached(keyID); ok {
		return valid, nil
	}

	var status remotestore.TunnelKeyStatus
	if err := s.rsc.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/tunnelkeys/%s/status", url.PathEscape(keyID)),
		Target: &status,
	}); err != nil {
		return false, fmt.Errorf("error checking tunnel key: %w", err)
	}

	s.mu.Lock()
	s.validity[keyID] = cachedValidity{valid: status.Valid, checked: time.Now()}
	s.mu.Unlock()
	return status.Valid, nil
}

func (s *McpTunnelKeyStore) cached(keyID string) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	held, ok := s.validity[keyID]
	if !ok || time.Since(held.checked) >= validityTTL {
		return false, false
	}
	return held.valid, true
}

// TouchTunnelKey records that a key was used. It is advisory, so a failure to
// record it must not fail the request that prompted it.
func (s *McpTunnelKeyStore) TouchTunnelKey(ctx context.Context, keyID string, at time.Time) error {
	return s.rsc.Post(ctx, requestInfo{
		Path: fmt.Sprintf("/tunnelkeys/%s/used", url.PathEscape(keyID)),
	}, remotestore.TunnelKeyUse{At: at})
}

var _ mcp.TunnelKeyStore = (*McpTunnelKeyStore)(nil)
