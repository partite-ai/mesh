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

// The server refuses a credential it will not accept with 401, however it is
// wrong, so a caller cannot tell a revoked key from an unknown one.
func TestResolveReportsARefusalAsAnInvalidKey(t *testing.T) {
	store := keyStoreAgainst(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))

	_, err := store.ResolveTunnelKey(context.Background(), "KID", "wrong")
	if !errors.Is(err, mcp.ErrTunnelKeyInvalid) {
		t.Fatalf("a refusal reported %v, want ErrTunnelKeyInvalid", err)
	}
}

// A check that could not be made, such as with the configuration server down,
// says nothing about the key, so a relay is not told its key is invalid.
func TestResolveDoesNotReportAnOutageAsAnInvalidKey(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusServiceUnavailable, http.StatusForbidden, http.StatusNotFound} {
		store := keyStoreAgainst(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		_, err := store.ResolveTunnelKey(context.Background(), "KID", "the-secret")
		if err == nil || errors.Is(err, mcp.ErrTunnelKeyInvalid) {
			t.Errorf("status %d reported %v, want an error that is not ErrTunnelKeyInvalid", status, err)
		}
	}

	unreachable := keyStoreAgainst(t, http.NotFoundHandler())
	unreachable.rsc.baseURL = &url.URL{Scheme: "http", Host: "127.0.0.1:1", Path: "/"}
	_, err := unreachable.ResolveTunnelKey(context.Background(), "KID", "the-secret")
	if err == nil || errors.Is(err, mcp.ErrTunnelKeyInvalid) {
		t.Errorf("an unreachable server reported %v, want an error that is not ErrTunnelKeyInvalid", err)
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
