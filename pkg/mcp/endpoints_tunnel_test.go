package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// stubTunnelKeyStore resolves one credential and can withdraw it, so the
// revocation checks can be exercised.
type stubTunnelKeyStore struct {
	mu       sync.Mutex
	revoked  bool
	touched  int
	resolves int
}

func (s *stubTunnelKeyStore) ResolveTunnelKey(_ context.Context, kid, _ string) (*TunnelKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resolves++
	if s.revoked || kid != "KID" {
		return nil, ErrTunnelKeyInvalid
	}
	return &TunnelKey{
		ID:             "key-1",
		ConnectionID:   "conn-1",
		SubscriptionID: "sub-1",
		Label:          "laptop-bob",
	}, nil
}

func (s *stubTunnelKeyStore) IsTunnelKeyValid(_ context.Context, keyID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.revoked && strings.HasPrefix(keyID, "key-"), nil
}

func (s *stubTunnelKeyStore) TouchTunnelKey(context.Context, string, time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.touched++
	return nil
}

func (s *stubTunnelKeyStore) revoke() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked = true
}

// endpointQueueStore hands out queued messages and records what comes back.
type endpointQueueStore struct {
	mu sync.Mutex

	outbound  chan *DeliveredRequest
	responses map[string]*QueueRequest
	released  []string
	extended  []string

	// knownReceipts are the receipts this store will accept. Anything else is
	// stale, which is what a relay whose lease expired holds.
	knownReceipts map[string]bool

	// takenBy records the subscription each take was made for, and takenWith the
	// tool hashes it was made with.
	takenBy   []string
	takenWith [][]string
	// takenWithCapabilities records the capabilities each take was made with.
	takenWithCapabilities [][]string
}

func newEndpointQueueStore() *endpointQueueStore {
	return &endpointQueueStore{
		outbound:      make(chan *DeliveredRequest, 4),
		responses:     make(map[string]*QueueRequest),
		knownReceipts: map[string]bool{"receipt-1": true},
	}
}

func (s *endpointQueueStore) TakeOutboundRequest(ctx context.Context, _ string, subscription *Subscription, toolHashes []string, capabilities []string, _ optional.Optional[time.Duration]) (*DeliveredRequest, error) {
	s.mu.Lock()
	if subscription != nil {
		s.takenBy = append(s.takenBy, subscription.ID)
	}
	s.takenWith = append(s.takenWith, toolHashes)
	s.takenWithCapabilities = append(s.takenWithCapabilities, capabilities)
	s.mu.Unlock()

	// A test queues a message before it polls, so the fake answers at once:
	// with what is queued, or as a wait that ended with nothing.
	select {
	case delivered := <-s.outbound:
		return delivered, nil
	default:
		return nil, context.DeadlineExceeded
	}
}

func (s *endpointQueueStore) known(receipt string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.knownReceipts[receipt]
}

func (s *endpointQueueStore) CompleteRequest(_ context.Context, receipt string, content *QueueRequest) error {
	if !s.known(receipt) {
		return ErrUnknownReceipt
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.responses[receipt] = content
	return nil
}

func (s *endpointQueueStore) ExtendRequestLease(_ context.Context, receipt string, _ optional.Optional[time.Duration]) error {
	if !s.known(receipt) {
		return ErrUnknownReceipt
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.extended = append(s.extended, receipt)
	return nil
}

func (s *endpointQueueStore) ReleaseRequest(_ context.Context, receipt string) error {
	if !s.known(receipt) {
		return ErrUnknownReceipt
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released = append(s.released, receipt)
	return nil
}

func (s *endpointQueueStore) response(receipt string) *QueueRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.responses[receipt]
}

// tunnelFixture is the endpoints plus everything they were built from, so a test
// can revoke a key or read back what was recorded.
type tunnelFixture struct {
	server   *httptest.Server
	queue    *endpointQueueStore
	keys     *stubTunnelKeyStore
	sessions *MemRelaySessionStore
}

func newTunnelEndpoints(t *testing.T) *tunnelFixture {
	t.Helper()

	queue := newEndpointQueueStore()
	keys := &stubTunnelKeyStore{}
	sessions := NewMemRelaySessionStore(sessionIdleTimeout)
	t.Cleanup(sessions.Close)

	endpoints := NewMcpTunnelEndpoints(
		queueStoreAdapter{endpointQueueStore: queue},
		sessions,
		&fakeSubscriptionStore{subscriptions: []*Subscription{{ID: "sub-1", Name: "dev"}}},
		keys,
	)

	// A short heartbeat keeps the tests fast: revocation lands on a relay that is
	// not polling once per heartbeat.
	endpoints.WithHeartbeatInterval(20 * time.Millisecond)

	server := httptest.NewServer(endpoints)
	t.Cleanup(server.Close)

	return &tunnelFixture{
		server:   server,
		queue:    queue,
		keys:     keys,
		sessions: sessions,
	}
}

// sessionIdleTimeout keeps the expiry test fast while staying comfortably
// longer than anything else here takes, so no other test races it.
const sessionIdleTimeout = time.Second

const declaration = `{"tools":{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}}`

// createSession registers a relay and returns its session token.
func (f *tunnelFixture) createSession(t *testing.T, body string) string {
	t.Helper()

	resp := f.postSession(t, body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("creating a session returned %d", resp.StatusCode)
	}

	var created struct {
		SessionToken        string `json:"session_token"`
		HeartbeatIntervalMS int64  `json:"heartbeat_interval_ms"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decoding the session: %v", err)
	}
	if created.SessionToken == "" {
		t.Fatal("no session token was returned")
	}
	if created.HeartbeatIntervalMS <= 0 {
		t.Fatalf("expected a heartbeat interval, got %d", created.HeartbeatIntervalMS)
	}
	return created.SessionToken
}

func (f *tunnelFixture) postSession(t *testing.T, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, f.server.URL+"/mcp/tunnel/sessions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer prt_tk_KID_secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("creating a session: %v", err)
	}
	return resp
}

// do sends one request with the given Authorization header.
func (f *tunnelFixture) do(t *testing.T, method, path, authorization, body string) *http.Response {
	t.Helper()

	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	var req *http.Request
	var err error
	if reader != nil {
		req, err = http.NewRequest(method, f.server.URL+path, reader)
	} else {
		req, err = http.NewRequest(method, f.server.URL+path, nil)
	}
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

// poll asks for work, with the lease a test that takes it relies on.
func (f *tunnelFixture) poll(t *testing.T, token string) *http.Response {
	t.Helper()
	return f.do(t, http.MethodPost, "/mcp/tunnel/work?wait_ms=50&lease_ms=60000", "Session "+token, "")
}

// A relay presents its tunnel key once, to create a session, and gets back a
// token that names the session and nothing else.
func TestTunnelEndpointsCreateASession(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	if _, _, err := ParseRelaySessionToken(token); err != nil {
		t.Fatalf("the session token is not well formed: %v", err)
	}
	// The token authorizes the session and cannot create another one.
	resp := f.do(t, http.MethodPost, "/mcp/tunnel/sessions", "Session "+token, declaration)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a session token created a session: %d", resp.StatusCode)
	}

	f.keys.mu.Lock()
	touched := f.keys.touched
	f.keys.mu.Unlock()
	if touched == 0 {
		t.Fatal("expected the key's use to be recorded")
	}
}

// An operator needs to know which relays are registered and where from. Mesh
// records that when the session is created, because there is nothing to ask
// afterwards.
func TestTunnelEndpointsRecordTheAttachment(t *testing.T) {
	f := newTunnelEndpoints(t)

	req, _ := http.NewRequest(http.MethodPost, f.server.URL+"/mcp/tunnel/sessions",
		strings.NewReader(`{"tools":{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]},`+
			`"client_info":{"name":"partite-mcp-relay","version":"0.1.0"}}`))
	req.Header.Set("Authorization", "Bearer prt_tk_KID_secret")
	// Two hops, as a relay behind a CDN and a load balancer would have.
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 198.51.100.4")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("creating a session: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("got %d", resp.StatusCode)
	}

	attached, err := f.sessions.LiveSessions(context.Background(), "conn-1", "sub-1")
	if err != nil {
		t.Fatalf("LiveSessions: %v", err)
	}
	if len(attached) != 1 {
		t.Fatalf("want one registered relay, got %d", len(attached))
	}

	session := attached[0]
	if session.TunnelKeyID != "key-1" || session.TunnelKeyLabel != "laptop-bob" {
		t.Errorf("the credential in use was not recorded: %+v", session)
	}
	if session.RemoteAddr == "" {
		t.Error("the peer address was not recorded")
	}
	// The client's own address is the first entry; the rest are the proxies it
	// passed through, which say nothing about where the relay is.
	if session.ForwardedFor != "203.0.113.7" {
		t.Errorf("expected the first forwarded address, got %q", session.ForwardedFor)
	}
	if session.ClientName != "partite-mcp-relay" || session.ClientVersion != "0.1.0" {
		t.Errorf("what the relay called itself was not recorded: %+v", session)
	}
	if session.CreatedAt.IsZero() {
		t.Error("the time of registration was not recorded")
	}
	if len(attached[0].Tools) != 1 {
		t.Errorf("the declared tools did not travel with the session: %+v", attached[0].Tools)
	}
}

// A key with the deprecated ptk_ prefix still creates a session.
func TestTunnelEndpointsAcceptTheLegacyPrefix(t *testing.T) {
	f := newTunnelEndpoints(t)

	resp := f.do(t, http.MethodPost, "/mcp/tunnel/sessions", "Bearer ptk_KID_secret", declaration)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("returned %d, want 200", resp.StatusCode)
	}
}

func TestTunnelEndpointsRejectABadCredential(t *testing.T) {
	f := newTunnelEndpoints(t)

	for _, header := range []string{"", "Bearer", "Bearer nonsense", "Bearer prt_tk_WRONG_secret", "Basic a2lkOnNlY3JldA==", "Session prt_tk_KID_secret"} {
		resp := f.do(t, http.MethodPost, "/mcp/tunnel/sessions", header, declaration)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("Authorization %q returned %d, want 401", header, resp.StatusCode)
		}
	}
}

// Everything but creating a session is authorized by the session token, under a
// scheme of its own.
func TestTunnelEndpointsRequireASessionToken(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	for _, header := range []string{"", "Bearer prt_tk_KID_secret", "Session pts_WRONG_secret", "Session " + token + "x"} {
		resp := f.do(t, http.MethodPost, "/mcp/tunnel/work?wait_ms=50", header, "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("Authorization %q polled work and returned %d, want 401", header, resp.StatusCode)
		}
	}
}

// A queued message reaches the relay with the MCP headers the message alone
// cannot express, and with the lease mesh is holding it for.
func TestTunnelEndpointsDeliverAQueuedMessage(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	f.queue.outbound <- &DeliveredRequest{
		Receipt: "receipt-1",
		Request: &QueueRequest{
			ConversationID: "convo-1",
			Message:        json.RawMessage(`{"jsonrpc":"2.0","id":"req-1","method":"tools/call","params":{"name":"echo"}}`),
		},
	}

	resp := f.poll(t, token)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("polling returned %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading the envelope: %v", err)
	}
	var envelope struct {
		Receipt        string          `json:"receipt"`
		ConversationID string          `json:"conversation_id"`
		LeaseMS        int64           `json:"lease_ms"`
		Request        json.RawMessage `json:"request"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decoding the envelope: %v", err)
	}
	if envelope.ConversationID != "convo-1" {
		t.Fatalf("got %+v", envelope)
	}
	// The receipt is what the relay ends the delivery with.
	if envelope.Receipt != "receipt-1" {
		t.Fatalf("expected the delivery's receipt, got %q", envelope.Receipt)
	}
	// The relay renews against what mesh granted, so mesh has to say.
	if envelope.LeaseMS != 60000 {
		t.Fatalf("expected the granted lease, got %d", envelope.LeaseMS)
	}
	if !strings.Contains(string(envelope.Request), `"tools/call"`) {
		t.Fatalf("the request did not travel: %s", envelope.Request)
	}
	// The method and the tool name are in the request. Sending them again as
	// headers told a relay nothing, so the field was removed.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatalf("decoding the envelope's fields: %v", err)
	}
	if _, ok := fields["headers"]; ok {
		t.Fatalf("the envelope still carries headers: %s", body)
	}

	// Matching happens at poll time, against the subscription the key named and
	// the tools this session declared.
	f.queue.mu.Lock()
	takenBy := append([]string(nil), f.queue.takenBy...)
	takenWith := append([][]string(nil), f.queue.takenWith...)
	f.queue.mu.Unlock()
	if len(takenBy) == 0 || takenBy[0] != "sub-1" {
		t.Fatalf("expected the take to be made for sub-1, got %v", takenBy)
	}
	if len(takenWith) == 0 || len(takenWith[0]) != 1 {
		t.Fatalf("expected the take to be pinned to this session's declaration, got %v", takenWith)
	}
}

// A poll that finds nothing says so, rather than holding the relay open.
func TestTunnelEndpointsReportNoWork(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	resp := f.poll(t, token)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("got %d, want 204", resp.StatusCode)
	}
}

// A relay is only ever offered a call built from a definition it declared, so
// one relay's poll cannot claim work pinned to another's newer tool.
func TestTunnelEndpointsPinWorkToTheSessionsOwnDeclaration(t *testing.T) {
	f := newTunnelEndpoints(t)

	older := f.createSession(t, declaration)
	// A second relay declares a different tool, which becomes what the
	// subscription offers.
	f.createSession(t, `{"tools":{"tools":[{"name":"restart","inputSchema":{"type":"object"}}]}}`)

	resp := f.poll(t, older)
	resp.Body.Close()

	f.queue.mu.Lock()
	takenWith := append([][]string(nil), f.queue.takenWith...)
	f.queue.mu.Unlock()

	if len(takenWith) != 1 {
		t.Fatalf("expected one take, got %d", len(takenWith))
	}
	echo := ToolHashes([]*ToolDefinition{{Name: "echo", InputSchema: json.RawMessage(`{"type":"object"}`)}})
	if len(takenWith[0]) != 1 || takenWith[0][0] != echo[0] {
		t.Fatalf("the poll was not pinned to this session's own tool: %v", takenWith[0])
	}
}

// Revocation stops work being claimed even by a relay whose stream is down, and
// the session it was using is deleted.
func TestTunnelEndpointsStopServingARevokedKey(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	f.keys.revoke()

	resp := f.poll(t, token)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a revoked key polled work and got %d, want 401", resp.StatusCode)
	}

	// The session is deleted, not only refused this once.
	if _, err := f.sessions.ResolveSession(context.Background(), sessionIDOf(t, token), "whatever"); err == nil {
		t.Fatal("the session outlived the key that created it")
	}
}

// A relay that is not polling finds out about revocation on the stream, so mesh
// does not have to terminate a connection for a withdrawn credential to land.
func TestTunnelEndpointsTerminateAStreamWhoseKeyWasRevoked(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	resp := f.do(t, http.MethodGet, "/mcp/tunnel/events", "Session "+token, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("opening the stream returned %d", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)
	if name, _ := readEventFrom(t, reader); name != EventHeartbeat {
		t.Fatalf("expected a heartbeat first, got %q", name)
	}

	f.keys.revoke()

	// Heartbeats may already be in flight, so read until the termination arrives.
	for range 40 {
		name, _ := readEventFrom(t, reader)
		if name == EventHeartbeat {
			continue
		}
		if name != EventTerminated {
			t.Fatalf("expected the session to be terminated, got %q", name)
		}
		return
	}
	t.Fatal("the stream kept beating after the key was revoked")
}

// A relay that is replacing its declaration hands up its live session, so there
// is no moment when mesh believes nothing is there.
func TestTunnelEndpointsReplaceALiveSession(t *testing.T) {
	f := newTunnelEndpoints(t)
	first := f.createSession(t, declaration)

	second := f.createSession(t, fmt.Sprintf(
		`{"tools":{"tools":[{"name":"restart","inputSchema":{"type":"object"}}]},"previous_session_token":%q}`, first))

	// The replaced session is deleted, and so is its declaration.
	resp := f.poll(t, first)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("the replaced session still polls: %d", resp.StatusCode)
	}

	attached, err := f.sessions.LiveSessions(context.Background(), "conn-1", "sub-1")
	if err != nil {
		t.Fatalf("LiveSessions: %v", err)
	}
	if len(attached) != 1 {
		t.Fatalf("want one registered relay after the replacement, got %d", len(attached))
	}
	if len(attached[0].Tools) != 1 || attached[0].Tools[0].Name != "restart" {
		t.Fatalf("the surviving session is not the replacement: %+v", attached[0].Tools)
	}

	resp = f.poll(t, second)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("the replacement cannot poll: %d", resp.StatusCode)
	}
}

// A subscription holds at most MaxLiveRelaySessions live sessions, and a relay
// over the limit is refused with 429. A relay replacing one of its own sessions
// still gets in, because the session it replaces is not counted.
func TestTunnelEndpointsCapTheLiveSessionsOfASubscription(t *testing.T) {
	f := newTunnelEndpoints(t)
	var last string
	for range MaxLiveRelaySessions {
		last = f.createSession(t, declaration)
	}

	resp := f.postSession(t, declaration)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("a session over the limit returned %d, want 429", resp.StatusCode)
	}

	replacement := f.createSession(t, fmt.Sprintf(
		`{"tools":{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]},"previous_session_token":%q}`, last))

	attached, err := f.sessions.LiveSessions(context.Background(), "conn-1", "sub-1")
	if err != nil {
		t.Fatalf("LiveSessions: %v", err)
	}
	if len(attached) != MaxLiveRelaySessions {
		t.Fatalf("%d live sessions after the replacement, want %d", len(attached), MaxLiveRelaySessions)
	}
	resp = f.poll(t, replacement)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("the replacement cannot poll: %d", resp.StatusCode)
	}
}

// Closing a session takes the relay's declaration down with it, which is what
// stops a clean shutdown looking like a relay that is merely quiet.
func TestTunnelEndpointsCloseASession(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	resp := f.do(t, http.MethodDelete, "/mcp/tunnel/sessions", "Session "+token, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("got %d, want 204", resp.StatusCode)
	}

	attached, err := f.sessions.LiveSessions(context.Background(), "conn-1", "sub-1")
	if err != nil {
		t.Fatalf("LiveSessions: %v", err)
	}
	if len(attached) != 0 {
		t.Fatalf("the declaration outlived the session: %d still registered", len(attached))
	}

	resp = f.poll(t, token)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a closed session still polls: %d", resp.StatusCode)
	}
}

// A reply ends the delivery. No session token is sent: the receipt is the whole
// authorization, which is what stops a session ending mid-call from stranding
// the result.
func TestTunnelEndpointsAcceptAResponse(t *testing.T) {
	f := newTunnelEndpoints(t)

	// Even a withdrawn key does not stop a result already in flight from landing.
	f.keys.revoke()

	body := `{"response":{"jsonrpc":"2.0","id":"req-1","result":{"content":[]}}}`
	resp := f.do(t, http.MethodPost, "/mcp/tunnel/responses", "Receipt receipt-1", body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("got %d, want 204", resp.StatusCode)
	}
	if f.queue.response("receipt-1") == nil {
		t.Fatal("the response was not recorded")
	}
}

func TestTunnelEndpointsRejectANonJSONRPCResponse(t *testing.T) {
	f := newTunnelEndpoints(t)

	resp := f.do(t, http.MethodPost, "/mcp/tunnel/responses", "Receipt receipt-1", `{"response":{"not":"jsonrpc"}}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", resp.StatusCode)
	}
}

// Releasing is its own verb, so a renewal computed as a fraction of a remaining
// interval can never round down into giving the work away.
func TestTunnelEndpointsRenewAndReleaseAreSeparateVerbs(t *testing.T) {
	f := newTunnelEndpoints(t)

	resp := f.do(t, http.MethodPost, "/mcp/tunnel/leases?lease_ms=60000", "Receipt receipt-1", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("renewing got %d, want 204", resp.StatusCode)
	}

	resp = f.do(t, http.MethodDelete, "/mcp/tunnel/leases", "Receipt receipt-1", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("releasing got %d, want 204", resp.StatusCode)
	}

	f.queue.mu.Lock()
	released, extended := len(f.queue.released), len(f.queue.extended)
	f.queue.mu.Unlock()
	if released != 1 {
		t.Fatalf("expected one release, got %d", released)
	}
	if extended != 1 {
		t.Fatalf("expected one renewal, got %d", extended)
	}
}

// A receipt that matches nothing is 409, uniformly. Once a delivery is over mesh
// keeps no record of the receipt that ended it, so it cannot tell a consumed one
// from one that never existed.
func TestTunnelEndpointsRefuseAStaleReceipt(t *testing.T) {
	f := newTunnelEndpoints(t)

	cases := []struct {
		method, path, body string
	}{
		{http.MethodPost, "/mcp/tunnel/responses", `{"response":{"jsonrpc":"2.0","id":"req-1","result":{}}}`},
		{http.MethodPost, "/mcp/tunnel/leases?lease_ms=60000", ""},
		{http.MethodDelete, "/mcp/tunnel/leases", ""},
	}
	for _, tc := range cases {
		for _, receipt := range []string{"Receipt stale", "", "Bearer prt_tk_KID_secret", "Receipt " + strings.Repeat("a", maxReceiptBytes+1)} {
			resp := f.do(t, tc.method, tc.path, receipt, tc.body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusConflict {
				t.Fatalf("%s %s with %q returned %d, want 409", tc.method, tc.path, receipt, resp.StatusCode)
			}
		}
	}
}

// Every body a relay sends is read into memory before anything looks at it, and
// two of them are then stored. An authenticated relay is still a separate process
// that can have bugs.
func TestTunnelEndpointsRefuseAnOversizedBody(t *testing.T) {
	f := newTunnelEndpoints(t)

	cases := []struct {
		name          string
		path          string
		authorization string
		body          string
	}{
		{
			name:          "declaration",
			path:          "/mcp/tunnel/sessions",
			authorization: "Bearer prt_tk_KID_secret",
			body:          `{"tools":{"tools":[{"name":"echo","description":"` + strings.Repeat("a", maxDeclarationBytes) + `","inputSchema":{"type":"object"}}]}}`,
		},
		{
			name:          "response",
			path:          "/mcp/tunnel/responses",
			authorization: "Receipt receipt-1",
			body:          `{"response":{"jsonrpc":"2.0","id":"req-1","result":{"text":"` + strings.Repeat("a", maxResponseBytes) + `"}}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := f.do(t, http.MethodPost, tc.path, tc.authorization, tc.body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusRequestEntityTooLarge {
				t.Fatalf("got %d, want 413", resp.StatusCode)
			}
		})
	}
}

// A lease a relay names itself bounds how long a message is unreachable, because
// only another relay claiming it retires the receipt.
func TestTunnelEndpointsBoundTheLease(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	for _, lease := range []string{"31536000000", "-1000", "0", "500", "not-a-number"} {
		resp := f.do(t, http.MethodPost, "/mcp/tunnel/leases?lease_ms="+lease, "Receipt receipt-1", "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("renewing with lease_ms=%s got %d, want 400", lease, resp.StatusCode)
		}

		resp = f.do(t, http.MethodPost, "/mcp/tunnel/work?lease_ms="+lease, "Session "+token, "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("polling with lease_ms=%s got %d, want 400", lease, resp.StatusCode)
		}
	}
}

// A relay must say what it serves. The declaration is the only thing that tells
// mesh what exists, and it is what a conversation is offered while every relay is
// offline, so a relay registering without one leaves mesh with nothing to suspend
// a call against.
func TestTunnelEndpointsRequireADeclaredToolList(t *testing.T) {
	f := newTunnelEndpoints(t)

	resp := f.postSession(t, `{}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", resp.StatusCode)
	}
}

// A declaration over the tool list limits is refused, before anything is
// stored.
func TestTunnelEndpointsRefuseAToolListOverTheLimits(t *testing.T) {
	f := newTunnelEndpoints(t)

	tooMany := `{"tools":{"tools":[` + strings.TrimSuffix(strings.Repeat(`{},`, externaltool.MaxTools+1), ",") + `]}}`
	for name, body := range map[string]string{
		"too many tools": tooMany,
		"a tool unnamed": `{"tools":{"tools":[{}]}}`,
		"a long name":    `{"tools":{"tools":[{"name":"` + strings.Repeat("a", externaltool.MaxToolNameLength+1) + `"}]}}`,
		"a large tool":   `{"tools":{"tools":[{"name":"echo","description":"` + strings.Repeat("a", externaltool.MaxToolBytes) + `"}]}}`,
	} {
		resp := f.postSession(t, body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, resp.StatusCode)
		}
	}
}

// Serving nothing is a fine answer, and different from not answering.
func TestTunnelEndpointsAcceptAnEmptyToolList(t *testing.T) {
	f := newTunnelEndpoints(t)
	f.createSession(t, `{"tools":{"tools":[]}}`)
}

// A session with nothing holding it open and nothing polling it is a relay that
// has stopped without ending its session, and its declaration stops being current.
func TestTunnelEndpointsExpireAnIdleSession(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, declaration)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		attached, err := f.sessions.LiveSessions(context.Background(), "conn-1", "sub-1")
		if err != nil {
			t.Fatalf("LiveSessions: %v", err)
		}
		if len(attached) == 0 {
			resp := f.poll(t, token)
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("an expired session still polls: %d", resp.StatusCode)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the session never expired")
}

func sessionIDOf(t *testing.T, token string) string {
	t.Helper()
	id, _, err := ParseRelaySessionToken(token)
	if err != nil {
		t.Fatalf("parsing the session token: %v", err)
	}
	return id
}

func readEventFrom(t *testing.T, reader *bufio.Reader) (string, []byte) {
	t.Helper()

	var name string
	var data []byte
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("reading the event stream: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case line == "":
			return name, data
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = []byte(strings.TrimPrefix(line, "data: "))
		}
	}
}

// queueStoreAdapter fills in the parts of QueueRequestStore the endpoint tests do
// not exercise.
type queueStoreAdapter struct {
	*endpointQueueStore
}

func (a queueStoreAdapter) FindStalledRequests(context.Context, time.Time, string) ([]*StalledRequest, error) {
	return nil, nil
}

func (a queueStoreAdapter) FailRequest(context.Context, string, *QueueRequest) error { return nil }

func (a queueStoreAdapter) DeleteUnreadResponses(context.Context, time.Time) (int, error) {
	return 0, nil
}

func (a queueStoreAdapter) CreateRequest(context.Context, string, string, serializable.Value, *QueueRequest) error {
	return nil
}

func (a queueStoreAdapter) CreateNotification(context.Context, string, *QueueRequest) error {
	return nil
}

func (a queueStoreAdapter) SendSynchronousRequest(ctx context.Context, _, _ string, _ *QueueRequest) (*QueueRequest, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (a queueStoreAdapter) ClaimAsyncResponse(context.Context, time.Time) (*AsyncResponse, bool, error) {
	return nil, false, nil
}

func (a queueStoreAdapter) RetryAsyncResponse(context.Context, string, time.Time) error {
	return nil
}

func (a queueStoreAdapter) NextAsyncResponseRetry(context.Context) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (a queueStoreAdapter) WatchAsyncResponses() ResponseWatcher {
	return blockingWatcher{}
}

type blockingWatcher struct{}

func (blockingWatcher) Wait(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

func (blockingWatcher) Close() {}

// A wait past the cap is shortened rather than refused: the engine may answer
// sooner than asked whatever a relay names, so a relay has to handle an empty
// answer at any time regardless.
func TestTunnelEndpointsShortenALongWait(t *testing.T) {
	cases := []struct {
		query string
		want  time.Duration
		ok    bool
	}{
		{"", defaultWait, true},
		{"?wait_ms=5000", 5 * time.Second, true},
		{"?wait_ms=3600000", maxWait, true},
		{"?wait_ms=0", minWait, true},
		{"?wait_ms=1", minWait, true},
		{"?wait_ms=-1", 0, false},
		{"?wait_ms=soon", 0, false},
	}

	for _, tc := range cases {
		w := httptest.NewRecorder()
		got, ok := readWait(w, httptest.NewRequest(http.MethodPost, "/mcp/tunnel/work"+tc.query, nil))
		if ok != tc.ok {
			t.Fatalf("%q was %v, want accepted=%v", tc.query, ok, tc.ok)
		}
		if ok && got != tc.want {
			t.Fatalf("%q held for %v, want %v", tc.query, got, tc.want)
		}
		if !ok && w.Code != http.StatusBadRequest {
			t.Fatalf("%q returned %d, want 400", tc.query, w.Code)
		}
	}
}

// A relay's declared capabilities are kept by name and decide what its polls
// may be given. A capability set to null is not declared.
func TestTunnelEndpointsPollWithDeclaredCapabilities(t *testing.T) {
	f := newTunnelEndpoints(t)
	token := f.createSession(t, `{"tools":{"tools":[]},"capabilities":{"tools":{},"resources":{"subscribe":true},"prompts":null}}`)

	resp := f.poll(t, token)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("polling returned %d", resp.StatusCode)
	}

	f.queue.mu.Lock()
	taken := append([][]string(nil), f.queue.takenWithCapabilities...)
	f.queue.mu.Unlock()
	if len(taken) == 0 || strings.Join(taken[0], ",") != "resources,tools" {
		t.Fatalf("polled with capabilities %v, want [resources tools]", taken)
	}
}
