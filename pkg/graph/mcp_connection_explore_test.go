package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/mcp"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/modelg"
	"zombiezen.com/go/sqlite/sqlitex"
)

// toolServer is an MCP server that offers one tool and records how it was
// reached, which is what an overridden setting has to show up in.
type toolServer struct {
	server *httptest.Server

	mu            sync.Mutex
	authorization string
	headers       http.Header
	calledWith    json.RawMessage
}

func newToolServer(t *testing.T) *toolServer {
	t.Helper()
	target := &toolServer{}
	target.server = httptest.NewServer(http.HandlerFunc(target.serve))
	t.Cleanup(target.server.Close)
	return target
}

func (s *toolServer) serve(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Arguments json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	s.authorization = r.Header.Get("Authorization")
	s.headers = r.Header.Clone()
	s.mu.Unlock()

	if len(body.ID) == 0 {
		w.WriteHeader(http.StatusAccepted) // A notification.
		return
	}

	var result string
	switch body.Method {
	case "initialize":
		result = `{"protocolVersion":"2025-11-25","capabilities":{"tools":{}}}`
	case "tools/list":
		result = `{"tools":[{"name":"echo","description":"echoes","inputSchema":{"type":"object","properties":{"text":{"type":"string"}}}}]}`
	case "tools/call":
		s.mu.Lock()
		s.calledWith = body.Params.Arguments
		s.mu.Unlock()
		result = `{"content":[{"type":"text","text":"echoed"}]}`
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32601,"message":"Method not found"}}`)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, body.ID, result)
}

func (s *toolServer) observed() (authorization string, headers http.Header, arguments json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.authorization, s.headers.Clone(), s.calledWith
}

// emptyTestDB is a database with no tables, for a resolver whose stores are
// fakes but which still opens transactions.
func emptyTestDB(t *testing.T) *tx.DB {
	t.Helper()
	pool, err := sqlitex.NewPool("file:"+t.TempDir()+"/empty.db", sqlitex.PoolOptions{PoolSize: 2})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))
}

func newExploreResolver(t *testing.T, store mcp.ConnectionStore) *Resolver {
	return &Resolver{
		db:                 emptyTestDB(t),
		mcpConnectionStore: store,
		mcpRoundTripper:    http.DefaultTransport,
		gateway:            mcp.NewGateway(store, nil, nil),
		scopeChecker:       &authz.AllowAllScopeChecker{},
	}
}

// A connection that does not exist yet is browsed entirely from the overrides,
// which is the case of someone filling in the form.
func TestBrowseToolsWithNoStoredConnection(t *testing.T) {
	target := newToolServer(t)
	resolver := newExploreResolver(t, &fakeMcpConfigStore{})

	endpoint := target.server.URL
	tools, err := (&queryResolver{resolver}).McpConnectionTools(context.Background(), nil,
		&model.McpConnectionSettingsOverrides{
			TargetURL:         graphql.OmittableOf(&endpoint),
			HeaderCredentials: graphql.OmittableOf(&model.McpConnectionHeaderCredentials{Name: "X-Api-Key", Value: "k"}),
		})
	if err != nil {
		t.Fatalf("McpConnectionTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("got %+v", tools)
	}
	if tools[0].InputSchema == nil {
		t.Error("the tool's schema is what a form is built from, and it is missing")
	}
	if tools[0].Annotations == nil {
		t.Error("annotations are non-null in the schema, so they cannot be absent")
	}

	_, headers, _ := target.observed()
	if headers.Get("X-Api-Key") != "k" {
		t.Errorf("the supplied credentials were not used: %v", headers.Get("X-Api-Key"))
	}
}

// A stored connection is browsed with its own settings, except for what the
// caller replaced.
func TestBrowseToolsOverridesAStoredConnection(t *testing.T) {
	stored := newToolServer(t)
	replacement := newToolServer(t)

	store := &fakeMcpConfigStore{config: &mcp.StreamableHTTPConfig{
		Endpoint:   mustParseURL(t, stored.server.URL),
		AuthFlow:   mcp.AuthFlowHeader,
		HeaderName: "X-Api-Key",
		// The stored credential must not reach the replacement endpoint when the
		// caller asked for none.
		HeaderValue:  "stored-secret",
		RoundTripper: http.DefaultTransport,
	}}
	resolver := newExploreResolver(t, store)

	endpoint := replacement.server.URL
	yes := true
	_, err := (&queryResolver{resolver}).McpConnectionTools(context.Background(), storedConnectionID(t),
		&model.McpConnectionSettingsOverrides{
			TargetURL:     graphql.OmittableOf(&endpoint),
			NoCredentials: graphql.OmittableOf(&yes),
		})
	if err != nil {
		t.Fatalf("McpConnectionTools: %v", err)
	}

	_, headers, _ := replacement.observed()
	if headers.Get("X-Api-Key") != "" {
		t.Error("the stored credential leaked into a call that asked for none")
	}

	_, storedHeaders, _ := stored.observed()
	if len(storedHeaders) != 0 {
		t.Error("the stored endpoint was called even though it was replaced")
	}
}

// A call goes to the real server with the arguments given, and what it answers
// comes back in MCP's own shape.
func TestInvokeToolReturnsTheServersAnswer(t *testing.T) {
	target := newToolServer(t)
	resolver := newExploreResolver(t, &fakeMcpConfigStore{})

	endpoint := target.server.URL
	yes := true
	result, err := (&mutationResolver{resolver}).InvokeMcpConnectionTool(context.Background(), nil,
		&model.McpConnectionSettingsOverrides{
			TargetURL:     graphql.OmittableOf(&endpoint),
			NoCredentials: graphql.OmittableOf(&yes),
		}, "echo", map[string]any{"text": "hi"})
	if err != nil {
		t.Fatalf("InvokeMcpConnectionTool: %v", err)
	}
	if result.IsError {
		t.Fatalf("the call was reported as failed: %+v", result)
	}

	rendered, err := json.Marshal(result.Content)
	if err != nil {
		t.Fatalf("marshalling the content: %v", err)
	}
	if !strings.Contains(string(rendered), "echoed") {
		t.Errorf("the server's content did not come back: %s", rendered)
	}

	_, _, arguments := target.observed()
	if !strings.Contains(string(arguments), `"hi"`) {
		t.Errorf("the arguments did not reach the tool: %s", arguments)
	}
}

// A tool that takes no arguments is still called with an object, because a null
// there is rejected by some servers.
func TestInvokeToolWithoutArgumentsSendsAnObject(t *testing.T) {
	target := newToolServer(t)
	resolver := newExploreResolver(t, &fakeMcpConfigStore{})

	endpoint := target.server.URL
	yes := true
	_, err := (&mutationResolver{resolver}).InvokeMcpConnectionTool(context.Background(), nil,
		&model.McpConnectionSettingsOverrides{
			TargetURL:     graphql.OmittableOf(&endpoint),
			NoCredentials: graphql.OmittableOf(&yes),
		}, "echo", nil)
	if err != nil {
		t.Fatalf("InvokeMcpConnectionTool: %v", err)
	}

	_, _, arguments := target.observed()
	if string(arguments) != "{}" {
		t.Errorf("want an empty object, got %s", arguments)
	}
}

// Arguments that cannot describe a single target have to be refused rather than
// resolved one way or the other.
func TestExploreTargetValidation(t *testing.T) {
	resolver := newExploreResolver(t, &fakeMcpConfigStore{})
	endpoint := "https://example.test/mcp"
	basic := &model.McpConnectionBasicCredentials{Username: "u", Password: "p"}
	header := &model.McpConnectionHeaderCredentials{Name: "X-Api-Key", Value: "k"}
	yes := true

	cases := []struct {
		name      string
		overrides *model.McpConnectionSettingsOverrides
		want      string
	}{
		{
			name: "two kinds of credentials",
			overrides: &model.McpConnectionSettingsOverrides{
				TargetURL:         graphql.OmittableOf(&endpoint),
				BasicCredentials:  graphql.OmittableOf(basic),
				HeaderCredentials: graphql.OmittableOf(header),
			},
			want: "at most one kind of credentials",
		},
		{
			name: "credentials with noCredentials",
			overrides: &model.McpConnectionSettingsOverrides{
				TargetURL:        graphql.OmittableOf(&endpoint),
				BasicCredentials: graphql.OmittableOf(basic),
				NoCredentials:    graphql.OmittableOf(&yes),
			},
			want: "cannot be combined",
		},
		{
			name:      "nothing to run against",
			overrides: nil,
			want:      "supply mcpConnectionID",
		},
		{
			name: "relative url",
			overrides: &model.McpConnectionSettingsOverrides{
				TargetURL: graphql.OmittableOf(relativeURL()),
			},
			want: "must be absolute",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolver.prepareMcpExplore(context.Background(), nil, tc.overrides)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err.Error(), tc.want)
			}
		})
	}
}

// Nothing replaced means the connection is used as it is stored, whatever
// transport it has. Only then does the HTTP-only path get skipped.
func TestExploreTargetWithNoOverridesUsesTheStoredConnection(t *testing.T) {
	store := &recordingConnectionStore{}
	resolver := newExploreResolver(t, store)

	_, err := resolver.prepareMcpExplore(context.Background(), storedConnectionID(t),
		&model.McpConnectionSettingsOverrides{
			Tags: graphql.OmittableOf([]*common.Tag{{Name: "env", Value: "dev"}}),
		})
	if err != nil {
		t.Fatalf("prepareMcpExplore: %v", err)
	}
	if store.asked == 0 {
		t.Fatal("the stored connection was not loaded")
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parsing %q: %v", raw, err)
	}
	return parsed
}

func relativeURL() *string {
	relative := "/mcp"
	return &relative
}

// recordingConnectionStore reports whether the stored connection was loaded.
type recordingConnectionStore struct {
	asked int
}

func (s *recordingConnectionStore) GetConnection(context.Context, string) (mcp.Connection, error) {
	s.asked++
	// Any real connection will do: the test is about which path resolved it, not
	// about talking to anything.
	return mcp.NewStreamableHTTPConnection(mcp.StreamableHTTPConfig{ID: "conn-1"}), nil
}

// A deadline the exploration set is explained; one the caller set is not, because
// the caller already knows.
func TestDescribeExploreTimeout(t *testing.T) {
	limit := 30 * time.Second
	original := context.DeadlineExceeded

	caller := context.Background()
	expired, cancel := context.WithTimeout(caller, -time.Second)
	defer cancel()

	err := describeExploreTimeout(caller, expired, limit, original)
	described, ok := err.(perrors.ErrorWithMessage)
	if !ok {
		t.Fatalf("the timeout carries no message for the caller: %v", err)
	}
	if !strings.Contains(described.ErrorMessage(), "did not answer within") {
		t.Errorf("the timeout was not explained: %q", described.ErrorMessage())
	}

	cancelled, cancelCaller := context.WithCancel(context.Background())
	cancelCaller()
	if err := describeExploreTimeout(cancelled, expired, limit, original); err != original {
		t.Errorf("the caller's own cancellation was rewritten: %v", err)
	}

	live, cancelLive := context.WithCancel(context.Background())
	defer cancelLive()
	if err := describeExploreTimeout(caller, live, limit, original); err != original {
		t.Errorf("an unrelated failure was reported as a timeout: %v", err)
	}
}

// Browsing a stored connection with replaced settings uses its stored
// credentials, so it needs configuration:write.
func TestBrowsingAStoredConnectionWithReplacedSettingsNeedsWrite(t *testing.T) {
	replacement := newToolServer(t)
	store := &fakeMcpConfigStore{config: &mcp.StreamableHTTPConfig{
		Endpoint:     mustParseURL(t, "https://stored.example.com/mcp"),
		AuthFlow:     mcp.AuthFlowHeader,
		HeaderName:   "X-Api-Key",
		HeaderValue:  "stored-secret",
		RoundTripper: http.DefaultTransport,
	}}
	resolver := newExploreResolver(t, store)
	resolver.scopeChecker = authz.ContextScopeChecker{}
	readOnly := authz.WithAllowedScopes(context.Background(), authz.ScopeConfigurationRead)

	endpoint := replacement.server.URL
	_, err := (&queryResolver{resolver}).McpConnectionTools(readOnly, storedConnectionID(t),
		&model.McpConnectionSettingsOverrides{TargetURL: graphql.OmittableOf(&endpoint)})
	if err == nil || !strings.Contains(err.Error(), "configuration:write") {
		t.Errorf("err = %v, want a refusal naming configuration:write", err)
	}
	if authorization, _, _ := replacement.observed(); authorization != "" {
		t.Error("the stored credential reached the replacement endpoint")
	}
}
