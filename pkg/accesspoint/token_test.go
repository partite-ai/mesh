package accesspoint

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jwt"

	"github.com/partite-ai/mesh/pkg/credential"
)

const testAccessPointURL = "https://mesh.example/access-points/capt_1"

// epoch is when the tests' tokens are issued and checked.
var epoch = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

// testCredentials returns a credential service holding signing keys for
// capt_1, and the key that signs.
func testCredentials(t *testing.T) (credential.Service, credential.SigningKey) {
	t.Helper()
	ctx := context.Background()
	credentials := credential.NewStoreService(credential.NewMemoryStore(), nil)
	if err := credentials.CreateSigningKeys(ctx, SigningKeysKey("capt_1"), SigningKeyRotation); err != nil {
		t.Fatal(err)
	}
	keys, err := credentials.SigningKeys(ctx, SigningKeysKey("capt_1"))
	if err != nil {
		t.Fatal(err)
	}
	key, _ := keys.Current()
	return credentials, key
}

// selfIssuer is the access point at url as the issuer of its own tokens.
func selfIssuer(url string) []Issuer {
	keys := SigningKeysKey("capt_1")
	return []Issuer{{Issuer: url, Audience: url, SigningKeys: &keys}}
}

// A token the access point issues to a client checks against its keys and
// carries the client's ID as subject and its claims.
func TestClientTokenRoundTrips(t *testing.T) {
	credentials, key := testCredentials(t)
	client := &Client{ClientID: "C1", Claims: map[string]any{"tier": "gold", "sub": "ignored"}, TokenLifetime: time.Hour}
	token, err := issueClientToken(key, testAccessPointURL, client, epoch)
	if err != nil {
		t.Fatal(err)
	}

	caller, err := NewVerifier(http.DefaultClient, credentials).Verify(context.Background(), selfIssuer(testAccessPointURL), token, epoch.Add(time.Minute))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if caller.Issuer != testAccessPointURL || caller.Subject != "C1" || caller.Claims["tier"] != "gold" {
		t.Errorf("caller = %+v", caller)
	}
}

func TestClientTokenRefusals(t *testing.T) {
	credentials, key := testCredentials(t)
	token, err := issueClientToken(key, testAccessPointURL, &Client{ClientID: "C1", TokenLifetime: time.Hour}, epoch)
	if err != nil {
		t.Fatal(err)
	}
	otherCredentials, _ := testCredentials(t)

	for _, tc := range []struct {
		name        string
		url         string
		credentials credential.Service
		token       string
		now         time.Time
	}{
		{"expired", testAccessPointURL, credentials, token, epoch.Add(2 * time.Hour)},
		{"another key", testAccessPointURL, otherCredentials, token, epoch},
		{"another access point", "https://mesh.example/access-points/capt_2", credentials, token, epoch},
		{"tampered", testAccessPointURL, credentials, token[:len(token)-2] + "xx", epoch},
		{"not a token", testAccessPointURL, credentials, "nonsense", epoch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewVerifier(http.DefaultClient, tc.credentials).Verify(context.Background(), selfIssuer(tc.url), tc.token, tc.now)
			if !errors.Is(err, ErrInvalidToken) {
				t.Errorf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

// issuerToken signs a token as an outside issuer would.
func issuerToken(t *testing.T, key jwk.Key, claims map[string]any) string {
	t.Helper()
	tok := jwt.New()
	for name, value := range claims {
		if err := tok.Set(name, value); err != nil {
			t.Fatal(err)
		}
	}
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.RS256(), key))
	if err != nil {
		t.Fatal(err)
	}
	return string(signed)
}

func rsaKeys(t *testing.T, kid string) (private jwk.Key, public jwk.Set) {
	t.Helper()
	raw, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	private, err = jwk.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := private.Set(jwk.KeyIDKey, kid); err != nil {
		t.Fatal(err)
	}
	publicKey, err := private.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	public = jwk.NewSet()
	if err := public.AddKey(publicKey); err != nil {
		t.Fatal(err)
	}
	return private, public
}

// A token from a trusted issuer checks against its uploaded key set. Its
// audience is checked only when the issuer sets one, and a URL under the
// audience counts.
func TestIssuerTokenWithUploadedKeySet(t *testing.T) {
	private, public := rsaKeys(t, "k1")
	jwks, err := json.Marshal(public)
	if err != nil {
		t.Fatal(err)
	}
	claims := func(aud any) map[string]any {
		return map[string]any{"iss": "https://idp.example", "sub": "alice", "aud": aud, "exp": epoch.Add(time.Hour), "group": "admins"}
	}
	verifier := NewVerifier(http.DefaultClient, nil)

	for _, tc := range []struct {
		name     string
		audience string
		aud      any
		ok       bool
	}{
		{"exact audience", testAccessPointURL, testAccessPointURL, true},
		{"URL under the audience", testAccessPointURL, testAccessPointURL + "/meshes/cmsh_1/mcp", true},
		{"other audience", testAccessPointURL, "https://elsewhere.example", false},
		{"lookalike audience", testAccessPointURL, testAccessPointURL + "9", false},
		{"no audience checked", "", "https://elsewhere.example", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accessPoint := &AccessPoint{ID: "capt_1", Issuers: []Issuer{{Issuer: "https://idp.example", Audience: tc.audience, JWKS: jwks}}}
			caller, err := verifier.Verify(context.Background(), accessPoint.Issuers, issuerToken(t, private, claims(tc.aud)), epoch)
			if tc.ok && (err != nil || caller.Subject != "alice" || caller.Claims["group"] != "admins") {
				t.Fatalf("caller = %+v, err = %v", caller, err)
			}
			if !tc.ok && !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestIssuerTokenRefusals(t *testing.T) {
	private, public := rsaKeys(t, "k1")
	stranger, _ := rsaKeys(t, "k1")
	jwks, err := json.Marshal(public)
	if err != nil {
		t.Fatal(err)
	}
	accessPoint := &AccessPoint{ID: "capt_1", Issuers: []Issuer{{Issuer: "https://idp.example", JWKS: jwks}}}
	verifier := NewVerifier(http.DefaultClient, nil)

	for _, tc := range []struct {
		name   string
		key    jwk.Key
		claims map[string]any
	}{
		{"untrusted issuer", private, map[string]any{"iss": "https://other.example", "sub": "alice", "exp": epoch.Add(time.Hour)}},
		{"no issuer", private, map[string]any{"sub": "alice", "exp": epoch.Add(time.Hour)}},
		{"no expiry", private, map[string]any{"iss": "https://idp.example", "sub": "alice"}},
		{"no subject", private, map[string]any{"iss": "https://idp.example", "exp": epoch.Add(time.Hour)}},
		{"signed by another key", stranger, map[string]any{"iss": "https://idp.example", "sub": "alice", "exp": epoch.Add(time.Hour)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := verifier.Verify(context.Background(), accessPoint.Issuers, issuerToken(t, tc.key, tc.claims), epoch)
			if !errors.Is(err, ErrInvalidToken) {
				t.Errorf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

// A key set at a URL is fetched once and reused, and fetched again when a
// token names a key it lacks, which is how an issuer's new key is picked up.
func TestIssuerKeySetIsFetchedAgainForANewKey(t *testing.T) {
	first, firstPublic := rsaKeys(t, "k1")
	second, secondPublic := rsaKeys(t, "k2")
	var current atomic.Value
	current.Store(firstPublic)
	var fetches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		_ = json.NewEncoder(w).Encode(current.Load())
	}))
	t.Cleanup(server.Close)

	accessPoint := &AccessPoint{ID: "capt_1", Issuers: []Issuer{{Issuer: "https://idp.example", JwksURL: server.URL}}}
	verifier := NewVerifier(server.Client(), nil)
	verify := func(key jwk.Key, now time.Time) error {
		t.Helper()
		token := issuerToken(t, key, map[string]any{"iss": "https://idp.example", "sub": "alice", "exp": now.Add(time.Hour)})
		_, err := verifier.Verify(context.Background(), accessPoint.Issuers, token, now)
		return err
	}

	if err := verify(first, epoch); err != nil {
		t.Fatalf("first key: %v", err)
	}
	if err := verify(first, epoch.Add(time.Minute)); err != nil {
		t.Fatalf("first key again: %v", err)
	}
	if fetches.Load() != 1 {
		t.Fatalf("fetches = %d, want 1", fetches.Load())
	}

	current.Store(secondPublic)
	if err := verify(second, epoch.Add(2*time.Minute)); err != nil {
		t.Fatalf("second key: %v", err)
	}
	if fetches.Load() != 2 {
		t.Fatalf("fetches = %d, want 2", fetches.Load())
	}
}
