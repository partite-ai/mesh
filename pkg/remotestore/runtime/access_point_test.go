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

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

func accessPointResolverAgainst(t *testing.T, handler http.Handler) *AccessPointResolver {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewConfigCache(time.Minute, true, "")
	if err != nil {
		t.Fatal(err)
	}
	return NewAccessPointResolver(serverURL.JoinPath("/remotestore/configuration/"), "prt_ak_KEY_secret", cache)
}

// An access point is read from the configuration server, kept in the cache,
// and reported missing when the server has none.
func TestRemoteAccessPoint(t *testing.T) {
	var fetches atomic.Int32
	resolver := accessPointResolverAgainst(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/remotestore/configuration/accesspoints/capt_1" {
			http.NotFound(w, r)
			return
		}
		fetches.Add(1)
		_ = json.NewEncoder(w).Encode(remotestore.AccessPoint{
			ID:           "capt_1",
			IssuesTokens: true,
			Issuers:      []remotestore.AccessPointIssuer{{Issuer: "https://idp.example", JwksURL: "https://idp.example/jwks"}},
		})
	}))
	ctx := context.Background()

	for range 2 {
		exec, err := resolver.ResolveAccessPoint(ctx, "capt_1")
		if err != nil {
			t.Fatal(err)
		}
		exec(ctx, func(ctx context.Context, got *accesspoint.AccessPoint) {
			if !got.IssuesTokens || got.Issuers[0].JwksURL != "https://idp.example/jwks" {
				t.Errorf("access point = %+v", got)
			}
		})
	}
	if fetches.Load() != 1 {
		t.Errorf("fetches = %d, want 1", fetches.Load())
	}

	if _, err := resolver.ResolveAccessPoint(ctx, "capt_2"); !errors.Is(err, accesspoint.ErrNotFound) {
		t.Errorf("missing access point: err = %v", err)
	}
}

// A client's secret is checked by the configuration server; a refusal there is
// ErrInvalidClient here.
func TestRemoteResolveClient(t *testing.T) {
	resolver := accessPointResolverAgainst(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var presented remotestore.AccessPointClientPresentation
		if err := json.NewDecoder(r.Body).Decode(&presented); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/remotestore/configuration/accesspoints/capt_1/clients/resolve" || presented.Secret != "s3cret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(remotestore.AccessPointClient{ClientID: presented.ClientID, Claims: map[string]any{"team": "ops"}, TokenLifetimeSeconds: 600})
	}))
	ctx := context.Background()

	exec, err := resolver.ResolveClient(ctx, "capt_1", "C1", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	exec(ctx, func(ctx context.Context, client *accesspoint.Client) {
		if client.AccessPointID != "capt_1" || client.ClientID != "C1" || client.Claims["team"] != "ops" || client.TokenLifetime != 10*time.Minute {
			t.Errorf("client = %+v", client)
		}
	})
	if _, err := resolver.ResolveClient(ctx, "capt_1", "C1", "wrong"); !errors.Is(err, accesspoint.ErrInvalidClient) {
		t.Errorf("wrong secret: err = %v", err)
	}
}

// A client is read by its client ID alone for the authorization endpoint, and
// is invalid when the configuration server has none.
func TestRemoteResolveClientForAuthorization(t *testing.T) {
	resolver := accessPointResolverAgainst(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/remotestore/configuration/accesspoints/capt_1/clients/C1" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(remotestore.AccessPointClient{ClientID: "C1", TokenLifetimeSeconds: 600, RedirectURIs: []string{"https://app.example/callback"}})
	}))
	ctx := context.Background()

	exec, err := resolver.ResolveClientForAuthorization(ctx, "capt_1", "C1")
	if err != nil {
		t.Fatal(err)
	}
	exec(ctx, func(ctx context.Context, client *accesspoint.Client) {
		if client.AccessPointID != "capt_1" || client.ClientID != "C1" || len(client.RedirectURIs) != 1 || client.RedirectURIs[0] != "https://app.example/callback" {
			t.Errorf("client = %+v", client)
		}
	})
	if _, err := resolver.ResolveClientForAuthorization(ctx, "capt_1", "C9"); !errors.Is(err, accesspoint.ErrInvalidClient) {
		t.Errorf("unknown client: err = %v", err)
	}
}
