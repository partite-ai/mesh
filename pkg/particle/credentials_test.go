package particle

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/credential"
	creds "github.com/partite-ai/particles/credentials"
)

// tokenEndpoint issues a new access token on each request.
type tokenEndpoint struct {
	*httptest.Server
	requests  atomic.Int32
	grantType atomic.Value
}

func newTokenEndpoint(t *testing.T) *tokenEndpoint {
	t.Helper()
	e := &tokenEndpoint{}
	e.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.requests.Add(1)
		_ = r.ParseForm()
		e.grantType.Store(r.PostForm.Get("grant_type"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"renewed","token_type":"Bearer","expires_in":3600}`))
	}))
	t.Cleanup(e.Close)
	return e
}

func oauthMeta(tokenURL, flow string) creds.OAuth2Meta {
	return creds.OAuth2Meta{TokenURL: tokenURL, ClientID: "client", Scopes: []string{"read"}, Flow: flow}
}

// putOAuth stores an OAuth credential whose access token expires at expiry.
func putOAuth(t *testing.T, store creds.Store, meta creds.OAuth2Meta, expiry time.Time) creds.Descriptor {
	t.Helper()
	described, err := store.Put(context.Background(), "github", "oauth", meta,
		creds.Secret{Role: creds.SecretRoleAccessToken, Value: creds.AccessToken{Token: "first", Type: "Bearer", ExpiresAt: expiry}.Marshal()},
		creds.Secret{Role: creds.SecretRoleRefreshToken, Value: []byte("refresh")},
		creds.Secret{Role: creds.SecretRoleClientSecret, Value: []byte("shh")},
	)
	if err != nil {
		t.Fatal(err)
	}
	return described
}

func readAccessToken(t *testing.T, store creds.Store, id string) creds.AccessToken {
	t.Helper()
	raw, err := store.ReadSecret(context.Background(), id, creds.SecretRoleAccessToken)
	if err != nil {
		t.Fatal(err)
	}
	token, err := creds.UnmarshalAccessToken(raw)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// An OAuth credential reads back as stored, and its access token is the
// bundle the particles library reads.
func TestAParticleOAuthCredentialReadsBack(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	store := NewCredentialStore(credential.NewStoreService(credential.NewMemoryStore(), endpoint.Client()), "inst_1")
	put := putOAuth(t, store, oauthMeta(endpoint.URL, "authorization-code"), time.Now().Add(time.Hour))

	got, err := store.GetByName(context.Background(), "github")
	if err != nil {
		t.Fatal(err)
	}
	meta, ok := got.Meta.(creds.OAuth2Meta)
	if got.ID != put.ID || got.Method != "oauth" || !ok || meta.ClientID != "client" || meta.TokenURL != endpoint.URL {
		t.Fatalf("got %+v", got)
	}
	if byID, err := store.GetByID(context.Background(), put.ID); err != nil || byID.Name != "github" {
		t.Fatalf("by id: %+v, %v", byID, err)
	}
	if token := readAccessToken(t, store, put.ID); token.Token != "first" || token.Type != "Bearer" {
		t.Errorf("access token = %+v", token)
	}
	secret, err := store.ReadSecret(context.Background(), put.ID, creds.SecretRoleClientSecret)
	if err != nil || string(secret) != "shh" {
		t.Errorf("client secret = %q, %v", secret, err)
	}
	if endpoint.requests.Load() != 0 {
		t.Errorf("a current token was renewed")
	}
}

// An expired access token is renewed when the particle reads it.
func TestAnExpiredParticleTokenIsRenewedOnRead(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	store := NewCredentialStore(credential.NewStoreService(credential.NewMemoryStore(), endpoint.Client()), "inst_1")
	put := putOAuth(t, store, oauthMeta(endpoint.URL, "authorization-code"), time.Now().Add(-time.Minute))
	if token := readAccessToken(t, store, put.ID); token.Token != "renewed" {
		t.Errorf("access token = %q, want a renewed one", token.Token)
	}
	if got := endpoint.grantType.Load(); got != "refresh_token" {
		t.Errorf("grant type = %v", got)
	}
}

// A client credentials credential mints a new token when its token expires,
// with no refresh token.
func TestAParticleClientCredentialsTokenIsMinted(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	store := NewCredentialStore(credential.NewStoreService(credential.NewMemoryStore(), endpoint.Client()), "inst_1")
	put, err := store.Put(context.Background(), "github", "m2m", oauthMeta(endpoint.URL, OAuth2FlowClientCredentials),
		creds.Secret{Role: creds.SecretRoleAccessToken, Value: creds.AccessToken{Token: "first", ExpiresAt: time.Now().Add(-time.Minute)}.Marshal()},
		creds.Secret{Role: creds.SecretRoleClientSecret, Value: []byte("shh")},
	)
	if err != nil {
		t.Fatal(err)
	}
	if token := readAccessToken(t, store, put.ID); token.Token != "renewed" {
		t.Errorf("access token = %q, want a minted one", token.Token)
	}
	if got := endpoint.grantType.Load(); got != "client_credentials" {
		t.Errorf("grant type = %v", got)
	}
}

// The particle runtime refreshes by reading a refresh token and handing it to
// its refresher, then writing back what the refresher returned. The refresh
// token it reads names the credential, the refresher renews it through the
// service, and the write is dropped.
func TestTheRuntimeRefreshGoesThroughTheService(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	service := credential.NewStoreService(credential.NewMemoryStore(), endpoint.Client())
	store := NewCredentialStore(service, "inst_1")
	put := putOAuth(t, store, oauthMeta(endpoint.URL, "authorization-code"), time.Now().Add(time.Hour))

	handle, err := store.ReadSecret(context.Background(), put.ID, creds.SecretRoleRefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if string(handle) == "refresh" {
		t.Fatal("the runtime was handed the real refresh token")
	}
	refreshed, err := (&credentialRefresher{service: service, anyInstall: true}).Refresh(context.Background(), creds.RefreshRequest{RefreshToken: handle})
	if err != nil {
		t.Fatal(err)
	}
	if string(refreshed.AccessToken) != "renewed" {
		t.Fatalf("refreshed = %q", refreshed.AccessToken)
	}
	if err := store.WriteSecrets(context.Background(), put.ID, creds.Secret{Role: creds.SecretRoleAccessToken, Value: []byte("ignored")}); err != nil {
		t.Fatal(err)
	}
	if token := readAccessToken(t, store, put.ID); token.Token != "renewed" {
		t.Errorf("access token = %q, want the renewed one", token.Token)
	}
}

// An install's refresher renews that install's tokens and refuses another's,
// and so does one made with no install.
func TestAnInstallsRefresherRefusesAnotherInstallsToken(t *testing.T) {
	endpoint := newTokenEndpoint(t)
	service := credential.NewStoreService(credential.NewMemoryStore(), endpoint.Client())
	store := NewCredentialStore(service, "inst_1")
	put := putOAuth(t, store, oauthMeta(endpoint.URL, "authorization-code"), time.Now().Add(time.Hour))
	handle, err := store.ReadSecret(context.Background(), put.ID, creds.SecretRoleRefreshToken)
	if err != nil {
		t.Fatal(err)
	}

	for _, other := range []ID{"inst_2", ""} {
		if _, err := NewInstallCredentialRefresher(service, other).Refresh(context.Background(), creds.RefreshRequest{RefreshToken: handle}); err == nil {
			t.Errorf("install %q's refresher renewed inst_1's token", other)
		}
	}
	refreshed, err := NewInstallCredentialRefresher(service, "inst_1").Refresh(context.Background(), creds.RefreshRequest{RefreshToken: handle})
	if err != nil || string(refreshed.AccessToken) != "renewed" {
		t.Errorf("refreshed = %q, %v; want renewed", refreshed.AccessToken, err)
	}
}

// An API key credential is listed with its kind, and a missing secret reads as
// not set.
func TestAParticleAPIKeyIsListed(t *testing.T) {
	store := NewCredentialStore(credential.NewStoreService(credential.NewMemoryStore(), nil), "inst_1")
	meta := creds.APIKeyMeta{Location: creds.ApplySpec{Kind: creds.ApplyHeader, Name: "X-Key"}}
	put, err := store.Put(context.Background(), "my-api", "key", meta, creds.Secret{Role: creds.SecretRoleKey, Value: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	listed, err := store.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != put.ID || listed[0].Kind != creds.KindAPIKey || listed[0].Name != "my-api" {
		t.Fatalf("listed %+v", listed)
	}
	if _, err := store.ReadSecret(context.Background(), put.ID, creds.SecretRolePassword); !errors.Is(err, creds.ErrSecretNotSet) {
		t.Errorf("an unset secret: %v", err)
	}
	if method, err := store.ConfiguredMethod(context.Background(), "nothing"); err != nil || method != "" {
		t.Errorf("an unset credential's method: %q, %v", method, err)
	}
}
