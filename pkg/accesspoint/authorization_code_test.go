package accesspoint

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/credential"
)

const testVerifier = "dBjftJeZ4CVP-mJ92K27uhbUJU1p1r_wW1gFWFOEjXk"

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authorizeQuery(overrides map[string]string) string {
	query := url.Values{
		"response_type":         {"code"},
		"client_id":             {"C1"},
		"redirect_uri":          {"https://app.example/callback"},
		"code_challenge":        {challengeOf(testVerifier)},
		"code_challenge_method": {"S256"},
		"state":                 {"st4te"},
	}
	for name, value := range overrides {
		if value == "" {
			query.Del(name)
		} else {
			query.Set(name, value)
		}
	}
	return "/access-points/capt_1/oauth/authorize?" + query.Encode()
}

// authorize asks for a code and returns where the client was sent back to.
func (f *handlerFixture) authorize(t *testing.T, overrides map[string]string) *url.URL {
	t.Helper()
	w := f.do(http.MethodGet, authorizeQuery(overrides), "", "")
	if w.Code != http.StatusFound {
		t.Fatalf("authorize: %d %s", w.Code, w.Body)
	}
	location, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return location
}

func codeExchange(code, redirectURI, verifier string) string {
	return url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}.Encode()
}

// The authorization endpoint sends the client straight back with a code, and
// the client trades the code and its secret for the same token the client
// credentials grant gives.
func TestAuthorizationCodeFlow(t *testing.T) {
	f := newHandlerFixture(t)

	location := f.authorize(t, nil)
	query := location.Query()
	if got := location.Scheme + "://" + location.Host + location.Path; got != "https://app.example/callback" {
		t.Fatalf("redirected to %s", location)
	}
	if query.Get("state") != "st4te" || query.Get("iss") != "https://mesh.example/access-points/capt_1" || query.Get("code") == "" {
		t.Fatalf("redirect query = %v", query)
	}

	w := f.do(http.MethodPost, "/access-points/capt_1/oauth/token", "Basic "+basic("C1", "s3cret"),
		codeExchange(query.Get("code"), "https://app.example/callback", testVerifier))
	if w.Code != http.StatusOK {
		t.Fatalf("token: %d %s", w.Code, w.Body)
	}
	var issued struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil {
		t.Fatal(err)
	}
	f.api = nil
	if w := f.do(http.MethodGet, "/access-points/capt_1/conversations", "Bearer "+issued.AccessToken, ""); w.Code != http.StatusOK || f.api == nil || !f.api.owner {
		t.Errorf("API with the token: status %d, seen %+v", w.Code, f.api)
	}
}

func TestAuthorizationCodeExchangeIsRefused(t *testing.T) {
	f := newHandlerFixture(t)
	code := f.authorize(t, nil).Query().Get("code")
	const redirectURI = "https://app.example/callback"

	for _, tc := range []struct {
		name          string
		authorization string
		body          string
		want          int
		wantError     string
	}{
		{"no secret", "", codeExchange(code, redirectURI, testVerifier) + "&client_id=C1", http.StatusBadRequest, "invalid_request"},
		{"wrong secret", "Basic " + basic("C1", "nope"), codeExchange(code, redirectURI, testVerifier), http.StatusUnauthorized, "invalid_client"},
		{"wrong verifier", "Basic " + basic("C1", "s3cret"), codeExchange(code, redirectURI, strings.Repeat("a", 43)), http.StatusBadRequest, "invalid_grant"},
		{"no verifier", "Basic " + basic("C1", "s3cret"), codeExchange(code, redirectURI, ""), http.StatusBadRequest, "invalid_grant"},
		{"other redirect URI", "Basic " + basic("C1", "s3cret"), codeExchange(code, "http://localhost/oauth/callback", testVerifier), http.StatusBadRequest, "invalid_grant"},
		{"tampered code", "Basic " + basic("C1", "s3cret"), codeExchange(code+"x", redirectURI, testVerifier), http.StatusBadRequest, "invalid_grant"},
		{"no code", "Basic " + basic("C1", "s3cret"), codeExchange("", redirectURI, testVerifier), http.StatusBadRequest, "invalid_grant"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := f.do(http.MethodPost, "/access-points/capt_1/oauth/token", tc.authorization, tc.body)
			if w.Code != tc.want || !strings.Contains(w.Body.String(), tc.wantError) {
				t.Errorf("status %d body %s, want %d %q", w.Code, w.Body, tc.want, tc.wantError)
			}
		})
	}
}

// A code is not a token: the API refuses it as one.
func TestAuthorizationCodeIsNotAToken(t *testing.T) {
	f := newHandlerFixture(t)
	code := f.authorize(t, nil).Query().Get("code")
	if w := f.do(http.MethodGet, "/access-points/capt_1/conversations", "Bearer "+code, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("API with a code: status %d", w.Code)
	}
}

// An unknown client or a redirect URI the client didn't register is refused
// without a redirect. Other problems are reported to the client in the redirect.
func TestAuthorizeRefusals(t *testing.T) {
	f := newHandlerFixture(t)
	for _, tc := range []struct {
		name      string
		overrides map[string]string
	}{
		{"unknown client", map[string]string{"client_id": "C9"}},
		{"no client", map[string]string{"client_id": ""}},
		{"unregistered redirect URI", map[string]string{"redirect_uri": "https://evil.example/callback"}},
		{"no redirect URI", map[string]string{"redirect_uri": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := f.do(http.MethodGet, authorizeQuery(tc.overrides), "", "")
			if w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
				t.Errorf("status %d location %q, want 400 and no redirect", w.Code, w.Header().Get("Location"))
			}
		})
	}
	if w := f.do(http.MethodGet, strings.Replace(authorizeQuery(nil), "capt_1", "capt_9", 1), "", ""); w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
		t.Errorf("unknown access point: status %d location %q", w.Code, w.Header().Get("Location"))
	}

	for _, tc := range []struct {
		name      string
		overrides map[string]string
		wantError string
	}{
		{"token response type", map[string]string{"response_type": "token"}, "unsupported_response_type"},
		{"no challenge", map[string]string{"code_challenge": ""}, "invalid_request"},
		{"plain challenge", map[string]string{"code_challenge_method": "plain"}, "invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := f.authorize(t, tc.overrides).Query()
			if query.Get("error") != tc.wantError || query.Get("state") != "st4te" || query.Get("code") != "" {
				t.Errorf("redirect query = %v, want error %s", query, tc.wantError)
			}
		})
	}
}

// A loopback redirect URI matches on any port, and keeps the query it was
// registered with.
func TestAuthorizeLoopbackRedirectOnAnyPort(t *testing.T) {
	f := newHandlerFixture(t)
	location := f.authorize(t, map[string]string{"redirect_uri": "http://localhost:6274/oauth/callback"})
	if location.Host != "localhost:6274" || location.Path != "/oauth/callback" || location.Query().Get("code") == "" {
		t.Fatalf("redirected to %s", location)
	}
	w := f.do(http.MethodPost, "/access-points/capt_1/oauth/token", "Basic "+basic("C1", "s3cret"),
		codeExchange(location.Query().Get("code"), "http://localhost:6274/oauth/callback", testVerifier))
	if w.Code != http.StatusOK {
		t.Errorf("token: %d %s", w.Code, w.Body)
	}
}

func TestMetadataAdvertisesTheCodeFlow(t *testing.T) {
	f := newHandlerFixture(t)
	w := f.do(http.MethodGet, "/.well-known/oauth-authorization-server/access-points/capt_1", "", "")
	var server struct {
		AuthorizationEndpoint string   `json:"authorization_endpoint"`
		GrantTypes            []string `json:"grant_types_supported"`
		ResponseTypes         []string `json:"response_types_supported"`
		ChallengeMethods      []string `json:"code_challenge_methods_supported"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &server); err != nil {
		t.Fatal(err)
	}
	if server.AuthorizationEndpoint != "https://mesh.example/access-points/capt_1/oauth/authorize" ||
		strings.Join(server.GrantTypes, " ") != "client_credentials authorization_code" ||
		strings.Join(server.ResponseTypes, " ") != "code" ||
		strings.Join(server.ChallengeMethods, " ") != "S256" {
		t.Errorf("authorization server metadata = %+v", server)
	}
}

func TestReadAuthorizationCode(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	key := credential.SigningKey{ID: "k1", Secret: []byte(strings.Repeat("k", 32))}
	other := credential.SigningKey{ID: "k1", Secret: []byte(strings.Repeat("o", 32))}
	code, err := issueAuthorizationCode(key, authorizationCode{ClientID: "C1", RedirectURI: "https://app.example/callback", CodeChallenge: "c", ExpiresAt: now.Add(time.Minute).Unix()})
	if err != nil {
		t.Fatal(err)
	}

	read, err := readAuthorizationCode([]credential.SigningKey{key}, code, now)
	if err != nil || read.ClientID != "C1" || read.RedirectURI != "https://app.example/callback" || read.CodeChallenge != "c" {
		t.Errorf("read = %+v, %v", read, err)
	}
	if _, err := readAuthorizationCode([]credential.SigningKey{key}, code, now.Add(time.Minute)); err == nil {
		t.Error("an expired code was read")
	}
	if _, err := readAuthorizationCode([]credential.SigningKey{other}, code, now); err == nil {
		t.Error("a code signed by another key with the same ID was read")
	}
	if _, err := readAuthorizationCode(nil, code, now); err == nil {
		t.Error("a code was read with no keys")
	}
}
