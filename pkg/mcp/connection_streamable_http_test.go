package mcp

import (
	"compress/gzip"
	"context"
	stderrors "errors"
	"io"

	"encoding/json"
	"fmt"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeMCPServer is a legacy-era MCP server whose session behaviour can be
// configured to match what real servers do: some mint a session id and require
// it, some never mint one.
type fakeMCPServer struct {
	// mintSessionID, when set, is returned from initialize and required on
	// every later request.
	mintSessionID string
	// negotiatedVersion is the version initialize reports back.
	negotiatedVersion string
	// respondWithSSE answers requests with an event stream instead of JSON.
	respondWithSSE bool
	// contentTypeParams is appended to the response Content-Type.
	contentTypeParams string
	// preResponseNotifications are delivered on the response stream ahead of the
	// response itself, which only happens for SSE replies.
	preResponseNotifications []string
	// notifyOnMethod scopes preResponseNotifications to one method's response.
	// Empty attaches them to every response, including initialize, which makes
	// the delivery order relative to a later request non-deterministic.
	notifyOnMethod string
	// initializeStatus, when non-zero, is returned instead of handling requests.
	initializeStatus int

	mu       sync.Mutex
	requests []recordedRequest
	deleted  bool
	// forgottenSessionID is a session the server no longer knows, as after a
	// restart: a request carrying it gets a 404.
	forgottenSessionID string
	// toolsListCount counts tools/list calls so cache behaviour is observable.
	toolsListCount int
	// badToolResult makes tools/call return an unrecognized content type.
	badToolResult bool
	// oversizeToolList makes tools/list answer with more than maxResponseBody.
	oversizeToolList bool
	// toolCount, when set, makes tools/list answer with that many tools.
	toolCount int
}

type recordedRequest struct {
	method          string
	sessionID       string
	protocolVersion string
	accept          string
	headers         http.Header
}

func (f *fakeMCPServer) record(r recordedRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r)
}

func (f *fakeMCPServer) recorded() []recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedRequest(nil), f.requests...)
}

func (f *fakeMCPServer) requestFor(method string) (recordedRequest, bool) {
	for _, r := range f.recorded() {
		if r.method == method {
			return r, true
		}
	}
	return recordedRequest{}, false
}

func (f *fakeMCPServer) listCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.toolsListCount
}

func (f *fakeMCPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		f.mu.Lock()
		f.deleted = true
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		return
	}

	if f.initializeStatus != 0 {
		w.WriteHeader(f.initializeStatus)
		return
	}

	var body struct {
		// The id may be a string or a number depending on the client, so it is
		// echoed back verbatim.
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	f.record(recordedRequest{
		method:          body.Method,
		sessionID:       r.Header.Get("Mcp-Session-Id"),
		protocolVersion: r.Header.Get("MCP-Protocol-Version"),
		accept:          r.Header.Get("Accept"),
		headers:         r.Header.Clone(),
	})

	f.mu.Lock()
	mint, forgotten := f.mintSessionID, f.forgottenSessionID
	f.mu.Unlock()
	if forgotten != "" && r.Header.Get("Mcp-Session-Id") == forgotten {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	// Notifications carry no id and get an empty 202, as real servers do.
	if len(body.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	// Hugging Face and gitmcp.io reject requests that omit a session they minted.
	if mint != "" && body.Method != "initialize" && r.Header.Get("Mcp-Session-Id") == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"Session ID required"}}`)
		return
	}

	var result string
	switch body.Method {
	case "initialize":
		if mint != "" {
			w.Header().Set("Mcp-Session-Id", mint)
		}
		result = fmt.Sprintf(`{"protocolVersion":%q,"capabilities":{"tools":{}}}`, f.negotiatedVersion)
	case "tools/list":
		f.mu.Lock()
		f.toolsListCount++
		f.mu.Unlock()
		result = `{"tools":[{"name":"echo","title":"Echo","description":"echoes","inputSchema":{"type":"object"}}]}`
		if f.oversizeToolList {
			result = `{"tools":[{"name":"echo","description":"` + strings.Repeat("x", maxResponseBody) + `","inputSchema":{"type":"object"}}]}`
		}
		if f.toolCount > 0 {
			tools := make([]string, f.toolCount)
			for i := range tools {
				tools[i] = fmt.Sprintf(`{"name":"t%d","inputSchema":{"type":"object"}}`, i)
			}
			result = `{"tools":[` + strings.Join(tools, ",") + `]}`
		}
	case "tools/call":
		if f.badToolResult {
			result = `{"content":[{"type":"text","text":"keep me"},{"type":"something_new","x":1}]}`
		} else {
			result = `{"content":[{"type":"text","text":"ok"}]}`
		}
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":null,"error":{"code":-32601,"message":"Method not found"}}`)
		return
	}

	response := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, body.ID, result)

	if !f.respondWithSSE {
		w.Header().Set("Content-Type", "application/json"+f.contentTypeParams)
		fmt.Fprint(w, response)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream"+f.contentTypeParams)
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if f.notifyOnMethod == "" || f.notifyOnMethod == body.Method {
		for _, notification := range f.preResponseNotifications {
			fmt.Fprintf(w, "data: %s\n\n", notification)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
	fmt.Fprintf(w, "data: %s\n\n", response)
	if flusher != nil {
		flusher.Flush()
	}
}

// startFakeServer runs the fake server and returns its endpoint.
func startFakeServer(t *testing.T, server *fakeMCPServer) (*httptest.Server, *url.URL) {
	t.Helper()
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	endpoint, err := url.Parse(httpServer.URL)
	if err != nil {
		t.Fatalf("failed to parse test server URL: %v", err)
	}
	return httpServer, endpoint
}

// forgetSession makes the server forget the session it minted and mint next
// from then on, as a server that restarted does.
func (f *fakeMCPServer) forgetSession(next string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgottenSessionID, f.mintSessionID = f.mintSessionID, next
}

func newTestConnection(t *testing.T, server *fakeMCPServer) (*streamableHTTPConnection, *httptest.Server) {
	t.Helper()
	httpServer, endpoint := startFakeServer(t, server)

	return NewStreamableHTTPConnection(StreamableHTTPConfig{
		ID:           "test-connection",
		Endpoint:     endpoint,
		AuthFlow:     AuthFlowNone,
		RoundTripper: http.DefaultTransport,
	}), httpServer
}

func TestSessionMintingServerGetsSessionAndVersionHeaders(t *testing.T) {
	server := &fakeMCPServer{mintSessionID: "sess-1", negotiatedVersion: "2025-11-25"}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}

	if _, err := session.getTools(context.Background()); err != nil {
		t.Fatalf("getTools: %v", err)
	}

	init, ok := server.requestFor("initialize")
	if !ok {
		t.Fatal("server never saw an initialize request")
	}
	if init.sessionID != "" {
		t.Errorf("initialize carried a session id %q before one was minted", init.sessionID)
	}
	if !strings.Contains(init.accept, "text/event-stream") || !strings.Contains(init.accept, "application/json") {
		t.Errorf("Accept header must offer both content types, got %q", init.accept)
	}

	if _, ok := server.requestFor("notifications/initialized"); !ok {
		t.Error("initialized notification was not sent")
	}

	list, ok := server.requestFor("tools/list")
	if !ok {
		t.Fatal("server never saw a tools/list request")
	}
	if list.sessionID != "sess-1" {
		t.Errorf("tools/list session id = %q, want %q", list.sessionID, "sess-1")
	}
	if list.protocolVersion != "2025-11-25" {
		t.Errorf("tools/list protocol version = %q, want %q", list.protocolVersion, "2025-11-25")
	}

	if err := session.close(context.Background()); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	server.mu.Lock()
	deleted := server.deleted
	server.mu.Unlock()
	if !deleted {
		t.Error("destroy did not terminate the server session with DELETE")
	}
}

func TestSessionlessServerSendsNoSessionHeader(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25"}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}
	if _, err := session.getTools(context.Background()); err != nil {
		t.Fatalf("getTools: %v", err)
	}

	for _, r := range server.recorded() {
		if r.sessionID != "" {
			t.Errorf("%s carried session id %q against a server that mints none", r.method, r.sessionID)
		}
	}

	if err := session.close(context.Background()); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	server.mu.Lock()
	deleted := server.deleted
	server.mu.Unlock()
	if deleted {
		t.Error("destroy sent DELETE for a session that was never created")
	}
}

// The negotiated version is whatever the server answers with, not what the
// client asked for.
func TestNegotiatedVersionIsEchoedNotAssumed(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-03-26"}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}
	if _, err := session.getTools(context.Background()); err != nil {
		t.Fatalf("getTools: %v", err)
	}

	list, _ := server.requestFor("tools/list")
	if list.protocolVersion != "2025-03-26" {
		t.Errorf("protocol version header = %q, want the negotiated %q", list.protocolVersion, "2025-03-26")
	}
}

func TestSSEResponseStreamIsRead(t *testing.T) {
	server := &fakeMCPServer{
		negotiatedVersion: "2025-11-25",
		respondWithSSE:    true,
		notifyOnMethod:    "tools/list",
		preResponseNotifications: []string{
			`{"jsonrpc":"2.0","method":"notifications/progress","params":{"progress":1}}`,
		},
	}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}

	tools, err := session.getTools(context.Background())
	if err != nil {
		t.Fatalf("getTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("unexpected tools: %+v", tools)
	}
	if tools[0].Title != "Echo" {
		t.Errorf("tool title = %q, want %q", tools[0].Title, "Echo")
	}
}

// waitForToolListInvalidation blocks until the session has processed a
// tools/list_changed notification. The SDK delivers notifications on its reader
// goroutine, so invalidation is asynchronous with respect to the request that
// carried the notification.
func waitForToolListInvalidation(t *testing.T, session ConnectionTransport) {
	t.Helper()

	base := &session.(*sessionTransport).toolCache
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		base.mu.Lock()
		invalidated := base.generation > 0
		base.mu.Unlock()
		if invalidated {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("session never processed the tools/list_changed notification")
}

// A server may report the tool list changed on the same stream that carries an
// in-flight tools/list response. The fetch must not hold the tool-list lock
// across the request, or handling that notification deadlocks the reader.
func TestToolsListChangedDuringInFlightListIsNotCached(t *testing.T) {
	server := &fakeMCPServer{
		negotiatedVersion: "2025-11-25",
		respondWithSSE:    true,
		notifyOnMethod:    "tools/list",
		preResponseNotifications: []string{
			`{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`,
		},
	}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}

	// Run in a goroutine so a regression that reintroduces the deadlock fails
	// here rather than hanging until the test binary times out.
	done := make(chan error, 1)
	go func() {
		_, err := session.getTools(context.Background())
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("getTools: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("getTools deadlocked handling tools/list_changed on its own response stream")
	}

	if got := server.listCount(); got != 1 {
		t.Fatalf("tools/list called %d times, want 1", got)
	}

	waitForToolListInvalidation(t, session)

	// The list changed, so the next call must ask the server again rather than
	// serve a stale cache.
	if _, err := session.getTools(context.Background()); err != nil {
		t.Fatalf("second getTools: %v", err)
	}
	if got := server.listCount(); got != 2 {
		t.Errorf("tools/list called %d times after list_changed, want 2", got)
	}
}

func TestToolListIsCachedWhenNothingChanged(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25"}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}
	for range 3 {
		if _, err := session.getTools(context.Background()); err != nil {
			t.Fatalf("getTools: %v", err)
		}
	}
	if got := server.listCount(); got != 1 {
		t.Errorf("tools/list called %d times, want 1", got)
	}
}

func TestContentTypeParametersAreTolerated(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25", contentTypeParams: "; charset=utf-8"}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport with charset parameter: %v", err)
	}
	if _, err := session.getTools(context.Background()); err != nil {
		t.Fatalf("getTools with charset parameter: %v", err)
	}
}

// The hosted servers answer a deprecated HTTP+SSE URL with 404, 405 or 410. The
// error needs to say what to do about it.
func TestHandshakeFailureExplainsWithdrawnSSETransport(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusGone} {
		server := &fakeMCPServer{initializeStatus: status}
		conn, _ := newTestConnection(t, server)

		_, err := openTransport(context.Background(), conn, nil)
		if err == nil {
			t.Fatalf("status %d: expected an error", status)
		}
		withMessage, ok := errors.AsT[errors.ErrorWithMessage](err)
		if !ok {
			t.Fatalf("status %d: error carries no user-facing message: %v", status, err)
		}
		if !strings.Contains(withMessage.ErrorMessage(), "Streamable HTTP") {
			t.Errorf("status %d: user message does not mention the replacement transport: %q", status, withMessage.ErrorMessage())
		}
	}
}

// Content blocks are decoded against the negotiated protocol revision: the five
// types it defines are accepted and anything else is rejected rather than
// silently dropped. This records the scope of that rejection so it stays a known
// property.
//
//   - the call carrying the undefined block fails,
//   - the other content in the same result is not returned either,
//   - the session stays usable, and tools/list is unaffected.
//
// Unknown *fields* are still ignored, so a server adding fields to a defined
// block type is fine; only an undefined type is refused.
func TestUndefinedContentTypeFailsOneCallNotTheSession(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25"}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}

	server.mu.Lock()
	server.badToolResult = true
	server.mu.Unlock()

	_, err = session.callTool(context.Background(), &ToolCall{Params: &sdk.CallToolParams{Name: "echo"}})
	if err == nil {
		t.Fatal("expected an undefined content type to be refused")
	}
	if !strings.Contains(err.Error(), "something_new") {
		t.Errorf("error should name the offending type: %v", err)
	}

	if _, err := session.getTools(context.Background()); err != nil {
		t.Errorf("getTools after an undefined content block: %v", err)
	}

	server.mu.Lock()
	server.badToolResult = false
	server.mu.Unlock()

	result, err := session.callTool(context.Background(), &ToolCall{Params: &sdk.CallToolParams{Name: "echo"}})
	if err != nil {
		t.Fatalf("session should stay usable after an undefined content block, got %v", err)
	}
	if len(result.Content) == 0 {
		t.Error("no content on the recovery call")
	}
}

// A connection test has to establish a real MCP session. Probing with a bare
// request reported any reachable web server as working, so an ordinary web page
// looked like a configured MCP connection.
func TestConnectionRejectsEndpointThatAnswersButIsNotMCP(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
	}{
		{name: "web page", contentType: "text/html", body: "<html><body>hello</body></html>"},
		{name: "json that is not JSON-RPC", contentType: "application/json", body: `{"message":"welcome"}`},
		{name: "empty 200", contentType: "text/plain", body: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()

			endpoint, err := url.Parse(server.URL)
			if err != nil {
				t.Fatalf("parse endpoint: %v", err)
			}
			conn := NewStreamableHTTPConnection(StreamableHTTPConfig{
				ID: "test", Endpoint: endpoint, AuthFlow: AuthFlowNone, RoundTripper: http.DefaultTransport,
			})

			err = conn.Test(context.Background())
			if err == nil {
				t.Fatal("an endpoint that does not speak MCP was reported as working")
			}
			var unauthorized *UnauthorizedError
			if errors.As(err, &unauthorized) {
				t.Errorf("a non-MCP endpoint should not look like a refused authorization: %v", err)
			}

			withMessage, ok := errors.AsT[errors.ErrorWithMessage](err)
			if !ok {
				t.Fatalf("error carries no user-facing message: %v", err)
			}
			if !strings.Contains(withMessage.ErrorMessage(), "not as an MCP server") {
				t.Errorf("unexpected user message: %q", withMessage.ErrorMessage())
			}
		})
	}
}

// A URL that answers 404 or 405 is most likely not an MCP endpoint at all, and
// the message has to lead with that rather than with the withdrawn transport.
func TestConnectionRejectsEndpointThatRefusesTheRequest(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusGone} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		}))

		endpoint, err := url.Parse(server.URL)
		if err != nil {
			t.Fatalf("parse endpoint: %v", err)
		}
		conn := NewStreamableHTTPConnection(StreamableHTTPConfig{
			ID: "test", Endpoint: endpoint, AuthFlow: AuthFlowNone, RoundTripper: http.DefaultTransport,
		})

		err = conn.Test(context.Background())
		server.Close()

		if err == nil {
			t.Errorf("status %d was reported as working", status)
			continue
		}
		withMessage, ok := errors.AsT[errors.ErrorWithMessage](err)
		if !ok {
			t.Errorf("status %d: error carries no user-facing message: %v", status, err)
			continue
		}
		message := withMessage.ErrorMessage()
		if !strings.Contains(message, "MCP endpoint") {
			t.Errorf("status %d: message should name the likely cause first: %q", status, message)
		}
		if !strings.Contains(message, "Streamable HTTP") {
			t.Errorf("status %d: message should still mention the replacement transport: %q", status, message)
		}
	}
}

// A server that speaks MCP but turns the credentials down is a distinct outcome
// from one that cannot be used at all.
func TestConnectionReportsRejectedAuthorization(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse endpoint: %v", err)
	}
	conn := NewStreamableHTTPConnection(StreamableHTTPConfig{
		ID: "test", Endpoint: endpoint, AuthFlow: AuthFlowNone, RoundTripper: http.DefaultTransport,
	})

	err = conn.Test(context.Background())
	if err == nil {
		t.Fatal("expected the rejection to be reported")
	}

	var unauthorized *UnauthorizedError
	if !errors.As(err, &unauthorized) {
		t.Fatalf("a 401 should surface an *UnauthorizedError, got %v", err)
	}
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Errorf("StatusCode = %d, want 401", unauthorized.StatusCode)
	}
	// The underlying failure stays reachable for logs.
	if unauthorized.Unwrap() == nil {
		t.Error("the underlying error was dropped")
	}
}

// And a real MCP server passes.
func TestConnectionAcceptsMcpServer(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25"}
	conn, _ := newTestConnection(t, server)

	if err := conn.Test(context.Background()); err != nil {
		t.Fatalf("Test against an MCP server: %v", err)
	}
	if _, ok := server.requestFor("initialize"); !ok {
		t.Error("the connection test did not complete a handshake")
	}
}

// A 403 answers both an insufficient scope and a rejected Origin, which the
// transport requires a server to answer 403 to. Only a response that invites the
// client to authenticate is an authorization problem.
func TestForbiddenIsOnlyAnAuthorizationProblemWhenChallenged(t *testing.T) {
	cases := []struct {
		name             string
		challenge        string
		wantUnauthorized bool
	}{
		{
			name:             "insufficient scope",
			challenge:        `Bearer error="insufficient_scope", scope="files:write"`,
			wantUnauthorized: true,
		},
		{
			name:             "bare bearer challenge",
			challenge:        `Bearer realm="OAuth"`,
			wantUnauthorized: true,
		},
		{
			// What a server sends when it refuses the Origin.
			name:             "no challenge",
			challenge:        "",
			wantUnauthorized: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.challenge != "" {
					w.Header().Set("WWW-Authenticate", tc.challenge)
				}
				w.WriteHeader(http.StatusForbidden)
			}))
			defer server.Close()

			endpoint, err := url.Parse(server.URL)
			if err != nil {
				t.Fatalf("parse endpoint: %v", err)
			}
			conn := NewStreamableHTTPConnection(StreamableHTTPConfig{
				ID: "test", Endpoint: endpoint, AuthFlow: AuthFlowNone, RoundTripper: http.DefaultTransport,
			})

			err = conn.Test(context.Background())
			if err == nil {
				t.Fatal("expected the connection test to fail")
			}

			var unauthorized *UnauthorizedError
			if got := errors.As(err, &unauthorized); got != tc.wantUnauthorized {
				t.Errorf("errors.As(*UnauthorizedError) = %v, want %v (%v)", got, tc.wantUnauthorized, err)
			} else if got && unauthorized.StatusCode != http.StatusForbidden {
				t.Errorf("StatusCode = %d, want 403", unauthorized.StatusCode)
			}
		})
	}
}

// A 401 is unambiguous whether or not a challenge came with it.
func TestUnauthorizedWithoutChallengeIsStillAnAuthorizationProblem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse endpoint: %v", err)
	}
	conn := NewStreamableHTTPConnection(StreamableHTTPConfig{
		ID: "test", Endpoint: endpoint, AuthFlow: AuthFlowNone, RoundTripper: http.DefaultTransport,
	})

	var unauthorized *UnauthorizedError
	if err := conn.Test(context.Background()); !errors.As(err, &unauthorized) {
		t.Errorf("a 401 should surface an *UnauthorizedError, got %v", err)
	}
}

// A server can answer with a body of any size, and gzip makes a large one
// cheap to send. A body that is not an event stream fails to read once it
// passes maxResponseBody.
func TestAResponseBodyOverTheLimitFailsToRead(t *testing.T) {
	oversize := strings.Repeat("x", maxResponseBody+1)
	for name, handler := range map[string]http.HandlerFunc{
		"plain": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, oversize)
		},
		"gzip": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "gzip")
			zw := gzip.NewWriter(w)
			_, _ = io.WriteString(zw, oversize)
			_ = zw.Close()
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			client := &http.Client{Transport: &responseLimitRoundTripper{}}
			resp, err := client.Get(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			_, err = io.ReadAll(resp.Body)
			var tooLarge *http.MaxBytesError
			if !stderrors.As(err, &tooLarge) {
				t.Errorf("err = %v, want the read to fail at the limit", err)
			}
		})
	}
}

// An event stream stays open for the session and the SDK bounds each event,
// so its body is not cut.
func TestAnEventStreamIsNotCut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, strings.Repeat("x", maxResponseBody+1))
	}))
	defer srv.Close()
	client := &http.Client{Transport: &responseLimitRoundTripper{}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || len(body) != maxResponseBody+1 {
		t.Errorf("read %d bytes, %v; want the whole stream", len(body), err)
	}
}

// The limit is on every connection: a server that answers a tool listing with
// more than maxResponseBody fails the listing.
func TestAnOversizeToolListFails(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25", oversizeToolList: true}
	conn, _ := newTestConnection(t, server)

	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}
	if tools, err := session.getTools(context.Background()); err == nil {
		t.Fatalf("listed %d tools from an oversize answer", len(tools))
	}
}

// A tool list over the limits fails the listing rather than being held.
func TestAToolListOverTheLimitsFails(t *testing.T) {
	for _, count := range []int{externaltool.MaxTools, externaltool.MaxTools + 1} {
		conn, _ := newTestConnection(t, &fakeMCPServer{negotiatedVersion: "2025-11-25", toolCount: count})
		session, err := openTransport(context.Background(), conn, nil)
		if err != nil {
			t.Fatalf("openTransport: %v", err)
		}
		tools, err := session.getTools(context.Background())
		if over := count > externaltool.MaxTools; over != (err != nil) {
			t.Errorf("%d tools: listed %d, %v", count, len(tools), err)
		}
	}
}

// A connection follows a redirect on its endpoint's host, with its
// credentials, and refuses one to another host, so its credentials never reach
// it.
func TestAConnectionFollowsRedirectsOnlyOnItsEndpointsHost(t *testing.T) {
	var elsewhereReached atomic.Bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhereReached.Store(true)
	}))
	t.Cleanup(elsewhere.Close)

	server := &fakeMCPServer{negotiatedVersion: "2025-11-25"}
	mux := http.NewServeMux()
	mux.Handle("/mcp", server)
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mcp", http.StatusPermanentRedirect)
	})
	mux.HandleFunc("/elsewhere", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/mcp", http.StatusTemporaryRedirect)
	})
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)

	connect := func(path string) error {
		endpoint, err := url.Parse(httpServer.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return NewStreamableHTTPConnection(StreamableHTTPConfig{
			ID:           "test-connection",
			Endpoint:     endpoint,
			AuthFlow:     AuthFlowHeader,
			HeaderName:   "X-API-Key",
			HeaderValue:  "secret",
			RoundTripper: http.DefaultTransport,
		}).Test(context.Background())
	}

	if err := connect("/moved"); err != nil {
		t.Fatalf("Test through a redirect on the endpoint's host: %v", err)
	}
	if initialize, _ := server.requestFor("initialize"); initialize.headers.Get("X-API-Key") != "secret" {
		t.Errorf("the server got the key %q", initialize.headers.Get("X-API-Key"))
	}

	if err := connect("/elsewhere"); err == nil || !strings.Contains(err.Error(), "away from its endpoint") {
		t.Errorf("Test through a redirect to another host: %v", err)
	}
	if elsewhereReached.Load() {
		t.Error("the other host was sent a request")
	}
}

// A server that forgot the session, as one that restarted does, answers the
// next call with a 404 having acted on nothing. The call is made again on a new
// session rather than failing, and the transport stays usable.
func TestACallOnAForgottenSessionRunsOnANewOne(t *testing.T) {
	server := &fakeMCPServer{mintSessionID: "sess-1", negotiatedVersion: "2025-11-25"}
	conn, _ := newTestConnection(t, server)
	session, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}
	t.Cleanup(func() { _ = session.close(context.Background()) })
	if _, err := session.getTools(context.Background()); err != nil {
		t.Fatalf("getTools: %v", err)
	}

	server.forgetSession("sess-2")
	if _, err := session.callTool(context.Background(), &ToolCall{Params: &sdk.CallToolParams{Name: "echo"}}); err != nil {
		t.Fatalf("callTool after the server forgot the session: %v", err)
	}
	if !session.alive() {
		t.Error("the transport is not usable after it started a new session")
	}

	var calls []string
	for _, r := range server.recorded() {
		if r.method == "tools/call" {
			calls = append(calls, r.sessionID)
		}
	}
	if len(calls) != 2 || calls[0] != "sess-1" || calls[1] != "sess-2" {
		t.Errorf("tools/call was sent on sessions %v, want sess-1 then sess-2", calls)
	}
}

// A call waiting while another starts a new session gives up when its own
// context ends, rather than waiting as long as the other call does.
func TestARestartWaitEndsWithItsCaller(t *testing.T) {
	s := newSessionTransport(nil, nil)
	// Another call is starting a session.
	s.restarting <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.restart(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("restart = %v, want the caller's cancellation", err)
	}
}

// A session started on a transport that was closed meanwhile is closed rather
// than kept, so its connection to the server does not stay open.
func TestASessionStartedOnAClosedTransportIsClosed(t *testing.T) {
	server := &fakeMCPServer{mintSessionID: "sess-1", negotiatedVersion: "2025-11-25"}
	conn, _ := newTestConnection(t, server)
	transport, err := openTransport(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("openTransport: %v", err)
	}
	s := transport.(*sessionTransport)
	if err := s.close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
	server.mu.Lock()
	server.deleted = false
	server.mintSessionID = "sess-2"
	server.mu.Unlock()

	if err := s.start(context.Background()); err == nil {
		t.Fatal("a session was started on a closed transport")
	}
	server.mu.Lock()
	deleted := server.deleted
	server.mu.Unlock()
	if !deleted {
		t.Error("the session started on the closed transport was left open on the server")
	}
}
