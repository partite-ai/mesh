package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// A signing key set is read from the cloud's credential API, its keys one
// secret each, and kept for a while rather than read for every token.
func TestRemoteSigningKeysAreKept(t *testing.T) {
	var fetches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/access_point/capt_1/signing_keys":
			fetches.Add(1)
			_ = json.NewEncoder(w).Encode(remotestore.CredentialDescription{
				OwnerKind: "access_point",
				OwnerID:   "capt_1",
				Name:      "signing_keys",
				Method:    "signing_keys",
				Metadata:  json.RawMessage(`{"sign_for_seconds":3600,"check_for_seconds":60,"keys":[{"id":"k1","created_at":"2026-10-01T00:00:00Z"}]}`),
				Roles:     []string{"k1"},
			})
		case "/access_point/capt_1/signing_keys/secrets/k1":
			_ = json.NewEncoder(w).Encode(remotestore.CredentialSecret{Value: []byte("secret")})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	credentials := NewCredentialService(serverURL, "prt_ak_KEY_secret", time.Minute)
	ctx := context.Background()

	for range 2 {
		keys, err := credentials.SigningKeys(ctx, accesspoint.SigningKeysKey("capt_1"))
		if err != nil {
			t.Fatal(err)
		}
		if key, ok := keys.Current(); !ok || key.ID != "k1" || string(key.Secret) != "secret" {
			t.Errorf("keys = %+v", keys)
		}
	}
	if fetches.Load() != 1 {
		t.Errorf("fetches = %d, want 1", fetches.Load())
	}
}

// An access token is kept for the time it was given, so a credential replaced
// in the cloud is seen once that passes, though the token it replaced has not
// expired.
func TestARemoteAccessTokenIsKeptForItsTime(t *testing.T) {
	var issued atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp_connection/conn_1/connection/access_token" {
			http.NotFound(w, r)
			return
		}
		n := issued.Add(1)
		_ = json.NewEncoder(w).Encode(remotestore.CredentialAccessToken{
			AccessToken: fmt.Sprintf("token-%d", n),
			TokenType:   "Bearer",
			Expiry:      time.Now().Add(time.Hour),
		})
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	key := credential.Key{Owner: credential.Owner{Kind: "mcp_connection", ID: "conn_1"}, Name: "connection"}

	for _, tc := range []struct {
		ttl    time.Duration
		second string
	}{
		{time.Hour, "token-1"},
		{0, "token-2"},
	} {
		issued.Store(0)
		credentials := NewCredentialService(serverURL, "prt_ak_KEY_secret", tc.ttl)
		var got []string
		for range 2 {
			token, err := credentials.AccessToken(t.Context(), key)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, token.AccessToken)
		}
		if got[0] != "token-1" || got[1] != tc.second {
			t.Errorf("with a TTL of %s, the tokens were %v, want token-1 then %s", tc.ttl, got, tc.second)
		}
	}
}
