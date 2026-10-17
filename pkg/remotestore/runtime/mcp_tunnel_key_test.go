package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

func keyStoreAgainst(t *testing.T, handler http.Handler) *McpTunnelKeyStore {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parsing the server url: %v", err)
	}
	return NewMcpTunnelKeyStore(serverURL.JoinPath("/remotestore/configuration/"), "prt_ak_KEY_secret")
}

// The engine sends what the relay presented and is told what it resolved to. It
// never asks for a key, and what comes back carries no secret and no hash, so a
// runtime node holds nothing that would let it mint or verify a credential.
func TestResolveSendsThePresentedCredentialAndGetsNoKeyMaterial(t *testing.T) {
	var presented remotestore.TunnelKeyPresentation
	store := keyStoreAgainst(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/remotestore/configuration/tunnelkeys/resolve" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&presented); err != nil {
			t.Errorf("decoding the presentation: %v", err)
		}
		_ = json.NewEncoder(w).Encode(remotestore.TunnelKey{
			ID:             "key-1",
			ConnectionID:   "conn-1",
			SubscriptionID: "sub-1",
			Label:          "laptop-bob",
		})
	}))

	key, err := store.ResolveTunnelKey(context.Background(), "KID", "the-secret")
	if err != nil {
		t.Fatalf("ResolveTunnelKey: %v", err)
	}

	if presented.KeyID != "KID" || presented.Secret != "the-secret" {
		t.Fatalf("the credential was not sent as presented: %+v", presented)
	}
	if key.ID != "key-1" || key.ConnectionID != "conn-1" || key.SubscriptionID != "sub-1" {
		t.Fatalf("resolved to %+v", key)
	}
}

// A credential the server will not accept answers the same however it is wrong,
// so a caller cannot tell a revoked key from an unknown one.
func TestResolveReportsOneAnswerForEveryRefusal(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusForbidden} {
		store := keyStoreAgainst(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))

		_, err := store.ResolveTunnelKey(context.Background(), "KID", "wrong")
		if !errors.Is(err, mcp.ErrTunnelKeyInvalid) {
			t.Fatalf("status %d reported %v, want ErrTunnelKeyInvalid", status, err)
		}
	}
}

// The dispatch loop asks once per turn, so without a cache a busy stream would
// cost a round trip per delivered message.
func TestValidityIsCachedBriefly(t *testing.T) {
	var checks atomic.Int64
	store := keyStoreAgainst(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		checks.Add(1)
		_ = json.NewEncoder(w).Encode(remotestore.TunnelKeyStatus{Valid: true})
	}))

	for range 5 {
		valid, err := store.IsTunnelKeyValid(context.Background(), "key-1")
		if err != nil {
			t.Fatalf("IsTunnelKeyValid: %v", err)
		}
		if !valid {
			t.Fatal("expected the key to be valid")
		}
	}
	if got := checks.Load(); got != 1 {
		t.Fatalf("asked the configuration server %d times, want 1", got)
	}

	// The cache is short enough that revocation still lands inside the interval a
	// relay is promised.
	if validityTTL > 30*time.Second {
		t.Fatalf("validityTTL of %v outlives the keep-alive revocation is documented against", validityTTL)
	}
}
