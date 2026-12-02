package accesspoint

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/baseurl"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
)

type fakeResolver struct {
	accessPoint *AccessPoint
}

func (f *fakeResolver) ResolveAccessPoint(ctx context.Context, id string) (Executor, error) {
	if id != f.accessPoint.ID {
		return nil, ErrNotFound
	}
	return func(ctx context.Context, fn func(ctx context.Context, accessPoint *AccessPoint)) {
		fn(ctx, f.accessPoint)
	}, nil
}

func (f *fakeResolver) ResolveClient(ctx context.Context, accessPointID, clientID, secret string) (ClientExecutor, error) {
	if accessPointID != f.accessPoint.ID || clientID != "C1" || secret != "s3cret" {
		return nil, ErrInvalidClient
	}
	return f.client(accessPointID), nil
}

func (f *fakeResolver) ResolveClientForAuthorization(ctx context.Context, accessPointID, clientID string) (ClientExecutor, error) {
	if accessPointID != f.accessPoint.ID || clientID != "C1" {
		return nil, ErrInvalidClient
	}
	return f.client(accessPointID), nil
}

func (f *fakeResolver) client(accessPointID string) ClientExecutor {
	client := &Client{
		AccessPointID: accessPointID,
		ClientID:      "C1",
		Claims:        map[string]any{"tier": "gold"},
		TokenLifetime: time.Hour,
		RedirectURIs:  []string{"https://app.example/callback", "http://localhost/oauth/callback"},
	}
	return func(ctx context.Context, fn func(ctx context.Context, client *Client)) {
		fn(ctx, client)
	}
}

// seenRequest is what the API was handed.
type seenRequest struct {
	path          string
	rawPath       string
	query         url.Values
	authorization string
	owner         bool
}

func recordingAPI(seen **seenRequest) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = &seenRequest{
			path:          r.URL.Path,
			rawPath:       r.URL.EscapedPath(),
			query:         r.URL.Query(),
			authorization: r.Header.Get("Authorization"),
			owner:         ownerSet(r.Context()),
		}
	})
}

type handlerFixture struct {
	mux      *http.ServeMux
	resolver *fakeResolver
	api      *seenRequest
	token    string
}

func newHandlerFixture(t *testing.T) *handlerFixture {
	t.Helper()
	credentials, _ := testCredentials(t)
	resolver := &fakeResolver{
		accessPoint: &AccessPoint{
			ID:                     "capt_1",
			IssuesTokens:           true,
			AuthorizationServerURL: "https://idp.example",
		},
	}
	f := &handlerFixture{mux: http.NewServeMux(), resolver: resolver}
	NewResourceServer(resolver, NewVerifier(http.DefaultClient, credentials), recordingAPI(&f.api)).Register(f.mux)
	NewAuthorizationServer(resolver, credentials).Register(f.mux)
	f.token = f.issueToken(t)
	return f
}

func (f *handlerFixture) do(method, target, authorization string, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	base, _ := url.Parse("https://mesh.example")
	baseurl.BaseURLMiddleware(base, f.mux).ServeHTTP(w, r)
	return w
}

func (f *handlerFixture) issueToken(t *testing.T) string {
	t.Helper()
	w := f.do(http.MethodPost, "/access-points/capt_1/oauth/token", "", "grant_type=client_credentials&client_id=C1&client_secret=s3cret")
	if w.Code != http.StatusOK {
		t.Fatalf("token: %d %s", w.Code, w.Body)
	}
	var issued struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil {
		t.Fatal(err)
	}
	if issued.TokenType != "Bearer" || issued.ExpiresIn != 3600 || issued.AccessToken == "" {
		t.Fatalf("issued = %+v", issued)
	}
	return issued.AccessToken
}

func TestTokenEndpoint(t *testing.T) {
	f := newHandlerFixture(t)
	for _, tc := range []struct {
		name          string
		authorization string
		body          string
		want          int
		wantError     string
	}{
		{"basic auth", "Basic " + basic("C1", "s3cret"), "grant_type=client_credentials", http.StatusOK, ""},
		{"wrong secret", "", "grant_type=client_credentials&client_id=C1&client_secret=nope", http.StatusUnauthorized, "invalid_client"},
		{"wrong secret as basic auth", "Basic " + basic("C1", "nope"), "grant_type=client_credentials", http.StatusUnauthorized, "invalid_client"},
		{"other grant", "", "grant_type=password&client_id=C1&client_secret=s3cret", http.StatusBadRequest, "unsupported_grant_type"},
		{"no credentials", "", "grant_type=client_credentials", http.StatusBadRequest, "invalid_request"},
		{"both forms", "Basic " + basic("C1", "s3cret"), "grant_type=client_credentials&client_secret=s3cret", http.StatusBadRequest, "invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := f.do(http.MethodPost, "/access-points/capt_1/oauth/token", tc.authorization, tc.body)
			if w.Code != tc.want || !strings.Contains(w.Body.String(), tc.wantError) {
				t.Errorf("status %d body %s, want %d %q", w.Code, w.Body, tc.want, tc.wantError)
			}
		})
	}
	// A client of an access point that does not exist is refused like a
	// wrong secret.
	if w := f.do(http.MethodPost, "/access-points/capt_9/oauth/token", "", "grant_type=client_credentials&client_id=C1&client_secret=s3cret"); w.Code != http.StatusUnauthorized {
		t.Errorf("unknown access point: status %d", w.Code)
	}
}

func basic(id, secret string) string {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.SetBasicAuth(id, secret)
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Basic ")
}

// A request without a usable token gets 401 with a link to the metadata that
// says where to get one.
func TestAPIWithoutAUsableTokenIsChallenged(t *testing.T) {
	f := newHandlerFixture(t)
	for _, tc := range []struct {
		name, authorization, wantError string
	}{
		{"no token", "", ""},
		{"bad token", "Bearer nonsense", `error="invalid_token"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := f.do(http.MethodPost, "/access-points/capt_1/mcp/meshes/cmsh_1/latest", tc.authorization, "")
			challenge := w.Header().Get("WWW-Authenticate")
			if w.Code != http.StatusUnauthorized ||
				!strings.Contains(challenge, `resource_metadata="https://mesh.example/.well-known/oauth-protected-resource/access-points/capt_1/mcp/meshes/cmsh_1/latest"`) ||
				!strings.Contains(challenge, tc.wantError) {
				t.Errorf("status %d, challenge %q", w.Code, challenge)
			}
			if f.api != nil {
				t.Error("the request reached the API")
			}
		})
	}
}

// A token whose issuer's key set can't be fetched isn't refused as invalid:
// the caller is told to try again later.
func TestATokenFromAnUnreachableIssuerIsUnavailable(t *testing.T) {
	f := newHandlerFixture(t)
	private, _ := rsaKeys(t, "k1")
	stub := &issuerStub{}
	stub.down.Store(true)
	f.resolver.accessPoint.Issuers = []Issuer{{Issuer: "https://idp.example", JwksURL: stubURL}}
	f.mux = http.NewServeMux()
	credentials, _ := testCredentials(t)
	NewResourceServer(f.resolver, NewVerifier(&http.Client{Transport: stub}, credentials), recordingAPI(&f.api)).Register(f.mux)

	token := issuerToken(t, private, map[string]any{"iss": "https://idp.example", "sub": "u1", "exp": time.Now().Add(time.Hour).Unix()})
	w := f.do(http.MethodPost, "/access-points/capt_1/mcp/meshes/cmsh_1/latest", "Bearer "+token, "")
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") != "60" || f.api != nil {
		t.Errorf("status %d, Retry-After %q, API reached = %v", w.Code, w.Header().Get("Retry-After"), f.api != nil)
	}
}

// A request under an access point reaches the API with the access point's
// prefix taken off its path, its query kept, the caller's owner set and the
// token removed. An escaped slash stays inside its segment.
func TestAPIRequestsReachTheAPI(t *testing.T) {
	for _, tc := range []struct {
		name        string
		method      string
		target      string
		wantRawPath string
		wantQuery   url.Values
	}{
		{"mcp", http.MethodPost, "/access-points/capt_1/mcp/meshes/cmsh_1/latest?x=1",
			"/mcp/meshes/cmsh_1/latest", url.Values{"x": {"1"}}},
		{"conversation", http.MethodGet, "/access-points/capt_1/conversations/extid=t1",
			"/conversations/extid=t1", url.Values{}},
		{"escaped slash", http.MethodPost, "/access-points/capt_1/conversations/extid=a%2Fb/requests",
			"/conversations/extid=a%2Fb/requests", url.Values{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHandlerFixture(t)
			w := f.do(tc.method, tc.target, "Bearer "+f.token, "")
			if w.Code != http.StatusOK || f.api == nil {
				t.Fatalf("status %d %s, API reached = %v", w.Code, w.Body, f.api != nil)
			}
			if f.api.rawPath != tc.wantRawPath || f.api.query.Encode() != tc.wantQuery.Encode() {
				t.Errorf("reached %s?%s, want %s?%s", f.api.rawPath, f.api.query.Encode(), tc.wantRawPath, tc.wantQuery.Encode())
			}
			if f.api.authorization != "" || !f.api.owner {
				t.Errorf("authorization %q, owner set %v", f.api.authorization, f.api.owner)
			}
		})
	}
}

// The access point checks its own tokens only while it issues them, which is
// while it has clients.
func TestOwnTokensCheckOnlyWhileTheAccessPointIssuesThem(t *testing.T) {
	f := newHandlerFixture(t)
	f.resolver.accessPoint.IssuesTokens = false
	w := f.do(http.MethodPost, "/access-points/capt_1/mcp/meshes/cmsh_1/latest", "Bearer "+f.token, "")
	if w.Code != http.StatusUnauthorized || f.api != nil {
		t.Errorf("status %d, API reached = %v", w.Code, f.api != nil)
	}
}

func TestUnknownAccessPointIsNotFound(t *testing.T) {
	f := newHandlerFixture(t)
	w := f.do(http.MethodPost, "/access-points/capt_9/mcp/meshes/cmsh_1/latest", "Bearer "+f.token, "")
	if w.Code != http.StatusNotFound || f.api != nil {
		t.Errorf("status %d", w.Code)
	}
}

func TestMetadata(t *testing.T) {
	f := newHandlerFixture(t)

	w := f.do(http.MethodGet, "/.well-known/oauth-protected-resource/access-points/capt_1/mcp/meshes/cmsh_1/latest", "", "")
	var resource struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resource); err != nil {
		t.Fatal(err)
	}
	if resource.Resource != "https://mesh.example/access-points/capt_1/mcp/meshes/cmsh_1/latest" ||
		strings.Join(resource.AuthorizationServers, " ") != "https://idp.example https://mesh.example/access-points/capt_1" {
		t.Errorf("resource metadata = %+v", resource)
	}

	w = f.do(http.MethodGet, "/.well-known/oauth-authorization-server/access-points/capt_1", "", "")
	var server struct {
		Issuer        string `json:"issuer"`
		TokenEndpoint string `json:"token_endpoint"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &server); err != nil {
		t.Fatal(err)
	}
	if server.Issuer != "https://mesh.example/access-points/capt_1" || server.TokenEndpoint != server.Issuer+"/oauth/token" {
		t.Errorf("authorization server metadata = %+v", server)
	}
}

func ownerSet(ctx context.Context) bool {
	owner, ok := convruntime.OwnerFromContext(ctx)
	return ok && owner.AccessPointID == "capt_1" && owner.Subject == "C1" && owner.Issuer == "https://mesh.example/access-points/capt_1"
}
