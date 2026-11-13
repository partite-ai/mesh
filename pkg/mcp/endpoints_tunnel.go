package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	sdkjsonrpc "github.com/modelcontextprotocol/go-sdk/jsonrpc"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/optional"
)

// defaultHeartbeatInterval is how often the engine sends on an event stream.
//
// It is what a relay measures a stalled connection against, so it also bounds
// how long a revoked key takes to land on a relay that is not polling: the key
// is rechecked once per heartbeat.
const defaultHeartbeatInterval = 15 * time.Second

// Body limits. A relay is authenticated, but it is still a separate process that
// can have bugs, and every one of these bodies is read into memory before anything
// looks at it. Two of them are then stored.
//
// A declaration carries a whole tool list, and is stored once for each of a
// subscription's sessions. A response may legitimately be a document.
const (
	maxDeclarationBytes = 1 << 20
	maxResponseBytes    = 4 << 20
)

// Lease bounds.
//
// Without an upper bound a relay names its own: a lease of a year is accepted
// and the message it takes is unreachable for a year, because only a claim by
// someone else retires a receipt and nobody else can claim it. A relay renews
// while it works, so a long-running tool does not need a long lease.
//
// The lower bound keeps a relay from asking for a lease so short that the round
// trip delivering the message has already spent it.
const (
	minLease = time.Second
	maxLease = time.Hour
)

// defaultLease is what a relay that names none gets. It is short deliberately:
// a message lost between the claim and the relay reading it comes back when the
// lease expires, so this is how long that message sits idle.
const defaultLease = 30 * time.Second

// Poll waits. defaultWait is what a relay that names none gets; maxWait is the
// longest the engine will hold a poll open however long one asks for. A proxy
// gives up on a connection that stays silent too long, and the cloud's load
// balancer does after 60 seconds, so maxWait stays under that.
//
// minWait is the shortest: a poll that finds nothing waits at least that long
// before it answers, so a relay that asks for no wait does not poll in a tight
// loop.
const (
	defaultWait = 30 * time.Second
	minWait     = time.Second
	maxWait     = 50 * time.Second
)

// maxReceiptBytes bounds a presented receipt. It is opaque to a relay, so the
// only thing to check is that it is not an attempt to make the engine read
// something large before it can be rejected.
const maxReceiptBytes = 1024

// Authorization schemes. Everything that names a thing travels in Authorization
// under its own scheme, so it inherits the redaction that proxies, tracing
// agents and client libraries already apply to that header.
const (
	schemeBearer  = "bearer"
	schemeSession = "session"
	schemeReceipt = "receipt"
)

// McpTunnelEndpoints serves the relay-facing side of the tunnel protocol.
//
// No identifier appears in a path or a query. A tunnel key resolves to one
// (connection, subscription) pair, so a relay cannot ask for a subscription it
// was not issued a credential for: there is no parameter to validate.
type McpTunnelEndpoints struct {
	mux               *http.ServeMux
	requestStore      QueueRequestStore
	sessionStore      RelaySessionStore
	subscriptionStore SubscriptionStore
	keyStore          TunnelKeyStore

	// heartbeatInterval overrides defaultHeartbeatInterval.
	heartbeatInterval time.Duration
}

// WithHeartbeatInterval sets how often an event stream sends a heartbeat.
func (s *McpTunnelEndpoints) WithHeartbeatInterval(d time.Duration) *McpTunnelEndpoints {
	s.heartbeatInterval = d
	return s
}

func (s *McpTunnelEndpoints) heartbeat() time.Duration {
	if s.heartbeatInterval > 0 {
		return s.heartbeatInterval
	}
	return defaultHeartbeatInterval
}

func NewMcpTunnelEndpoints(
	requestStore QueueRequestStore,
	sessionStore RelaySessionStore,
	subscriptionStore SubscriptionStore,
	keyStore TunnelKeyStore,
) *McpTunnelEndpoints {
	mux := http.NewServeMux()

	s := &McpTunnelEndpoints{
		mux:               mux,
		requestStore:      requestStore,
		sessionStore:      sessionStore,
		subscriptionStore: subscriptionStore,
		keyStore:          keyStore,
	}

	// The tunnel key is presented once, here, and never again.
	mux.Handle("POST /mcp/tunnel/sessions", http.HandlerFunc(s.handleCreateSession))

	// The session token authorizes what a relay does for as long as it is
	// registered, and nothing more: it cannot create another session.
	mux.Handle("DELETE /mcp/tunnel/sessions", s.inSession(s.handleDeleteSession))
	mux.Handle("GET /mcp/tunnel/events", s.inSession(s.handleEvents))
	mux.Handle("POST /mcp/tunnel/work", s.inSession(s.handleWork))

	// A receipt is its own authorization: it was minted for one delivery and
	// permits nothing else. That fences a relay whose lease expired out of a
	// message another relay now holds, and it means a session ending between
	// delivery and completion cannot strand the work.
	mux.Handle("POST /mcp/tunnel/responses", s.withReceipt(s.handleResponse))
	mux.Handle("POST /mcp/tunnel/leases", s.withReceipt(s.handleRenewLease))
	mux.Handle("DELETE /mcp/tunnel/leases", s.withReceipt(s.handleReleaseLease))

	return s
}

func (s *McpTunnelEndpoints) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// authorization reads the Authorization header as a scheme and a value. The
// scheme is lowercased, because HTTP does not say it is case sensitive.
func authorization(r *http.Request) (scheme, value string) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return "", ""
	}
	scheme, value, found := strings.Cut(header, " ")
	if !found {
		return "", ""
	}
	return strings.ToLower(scheme), strings.TrimSpace(value)
}

// inSession resolves the session token and hands the session to the handler.
func (s *McpTunnelEndpoints) inSession(next func(http.ResponseWriter, *http.Request, *RelaySession)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, token := authorization(r)
		if scheme != schemeSession || token == "" {
			http.Error(w, "the session is gone", http.StatusUnauthorized)
			return
		}
		id, secret, err := ParseRelaySessionToken(token)
		if err != nil {
			http.Error(w, "the session is gone", http.StatusUnauthorized)
			return
		}

		session, err := s.sessionStore.ResolveSession(r.Context(), id, secret)
		if err != nil {
			if !errors.Is(err, ErrRelaySessionGone) {
				log.Error(r.Context(), "failed to resolve a relay session", "error", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			// A wrong token and an ended session are the same answer, so a caller
			// cannot tell them apart.
			http.Error(w, "the session is gone", http.StatusUnauthorized)
			return
		}
		next(w, r, session)
	}
}

// withReceipt reads the receipt a delivery is ended by.
func (s *McpTunnelEndpoints) withReceipt(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, receipt := authorization(r)
		if scheme != schemeReceipt || receipt == "" || len(receipt) > maxReceiptBytes {
			// Nothing is accepting a receipt that cannot be one. See
			// reportReceiptError for why this is not a 404.
			http.Error(w, "this delivery is over", http.StatusConflict)
			return
		}
		next(w, r, receipt)
	}
}

// resolveKey authenticates a presented tunnel key.
func (s *McpTunnelEndpoints) resolveKey(r *http.Request) (*TunnelKey, error) {
	scheme, credential := authorization(r)
	if scheme != schemeBearer || credential == "" {
		return nil, ErrTunnelKeyInvalid
	}
	kid, secret, legacy, err := ParseTunnelKey(credential)
	if err != nil {
		return nil, ErrTunnelKeyInvalid
	}
	if legacy {
		log.Warn(r.Context(), "Tunnel key sent with deprecated ptk_ prefix",
			"kid", kid,
			"remote_addr", r.RemoteAddr,
			"forwarded_for", forwardedFor(r),
			"user_agent", r.UserAgent())
	}
	return s.keyStore.ResolveTunnelKey(r.Context(), kid, secret)
}

// forwardedFor is the client address a proxy reported, if any.
//
// Only the first entry is taken: it is the one nearest the client, and the rest
// are the proxies in between. Nothing verifies it — a relay can send whatever it
// likes — so it is reported as what the proxy said rather than as the truth, and
// the peer address is kept alongside it.
func forwardedFor(r *http.Request) string {
	header := r.Header.Get("X-Forwarded-For")
	if header == "" {
		return ""
	}
	first, _, _ := strings.Cut(header, ",")
	return strings.TrimSpace(first)
}

// decodeBody reads a bounded JSON body, reporting false when it has already
// answered the request.
//
// The limit is enforced while reading rather than checked afterwards, so a body
// that lies about its length is still bounded.
func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, what string, into any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "the "+what+" is too large", http.StatusRequestEntityTooLarge)
			return false
		}
		http.Error(w, "invalid "+what, http.StatusBadRequest)
		return false
	}
	return true
}

// sessionRequest is the body a relay creates a session with.
type sessionRequest struct {
	// Tools is a tools/list result. Each tool is read with decodeTool, so its
	// schema keeps the order the server wrote it in.
	Tools *struct {
		Tools []json.RawMessage `json:"tools"`
	} `json:"tools"`

	// ClientInfo names the relay for an operator reading a list of them. Nothing
	// routes on it.
	ClientInfo *struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"client_info"`

	// Capabilities is the server's capabilities object, as MCP defines it. Only
	// the names of the capabilities are kept. A relay that sends none is given
	// tool calls only.
	Capabilities map[string]json.RawMessage `json:"capabilities"`

	// PreviousSessionToken is a live session this one replaces, so a relay whose
	// tool list changed does not leave a gap where the engine believes nothing is
	// there.
	PreviousSessionToken string `json:"previous_session_token"`
}

// capabilityNames returns the names of the declared capabilities, sorted. A
// capability set to null is not declared.
func capabilityNames(capabilities map[string]json.RawMessage) []string {
	names := make([]string, 0, len(capabilities))
	for name, value := range capabilities {
		if string(bytes.TrimSpace(value)) == "null" {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// sessionResponse is what creating a session returns. It says nothing about what
// the key resolved to: the relay sent no identifier and needs none back.
type sessionResponse struct {
	SessionToken        string `json:"session_token"`
	HeartbeatIntervalMS int64  `json:"heartbeat_interval_ms"`
}

// handleCreateSession registers a relay's declaration and opens a session.
func (s *McpTunnelEndpoints) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	key, err := s.resolveKey(r)
	if err != nil {
		if !errors.Is(err, ErrTunnelKeyInvalid) {
			log.Error(r.Context(), "failed to resolve a tunnel key", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		// A revoked, expired or wrong credential are all the same answer, so a
		// caller cannot tell them apart.
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var declaration sessionRequest
	if !decodeBody(w, r, maxDeclarationBytes, "session request", &declaration) {
		return
	}

	// A relay must say what it serves. The declaration is the only thing that
	// tells the engine what exists, and it is what a conversation is offered
	// while every relay is offline — a relay that registered without one would
	// leave the engine with nothing to queue against. An empty list is a fine
	// answer; not answering is not.
	if declaration.Tools == nil {
		http.Error(w, "the session request has no tools", http.StatusBadRequest)
		return
	}

	// Counted before any is read, so an oversized list costs nothing more.
	if len(declaration.Tools.Tools) > externaltool.MaxTools {
		http.Error(w, fmt.Sprintf("the session request has more than %d tools", externaltool.MaxTools), http.StatusBadRequest)
		return
	}
	var check externaltool.ToolListCheck
	tools := make([]*ToolDefinition, 0, len(declaration.Tools.Tools))
	for _, raw := range declaration.Tools.Tools {
		tool, err := decodeTool(raw)
		if err != nil {
			log.Info(r.Context(), "rejecting a declared tool", "error", err)
			http.Error(w, "invalid tool definition", http.StatusBadRequest)
			return
		}
		definition, err := toolDefinitionFromMCP(tool)
		if err != nil {
			log.Info(r.Context(), "rejecting a declared tool", "error", err)
			http.Error(w, "invalid tool definition", http.StatusBadRequest)
			return
		}
		if err := check.Add(definition.Name, definition.size()); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		tools = append(tools, definition)
	}

	if err := s.keyStore.TouchTunnelKey(r.Context(), key.ID, time.Now()); err != nil {
		// Advisory only: a failure to record use must not fail the request.
		log.Info(r.Context(), "could not record tunnel key use", "error", err)
	}

	session := &RelaySession{
		Tools: tools,
		// Hashed once, here, so neither a poll nor the sweeper has to recompute
		// them.
		ToolHashes:   ToolHashes(tools),
		Capabilities: capabilityNames(declaration.Capabilities),
		RemoteAddr:   r.RemoteAddr,
		ForwardedFor: forwardedFor(r),
	}
	if declaration.ClientInfo != nil {
		session.ClientName = declaration.ClientInfo.Name
		session.ClientVersion = declaration.ClientInfo.Version
	}

	// The new session is registered before the previous one is removed, so there
	// is no moment when the engine believes nothing is there.
	previous := s.previousSession(r.Context(), key, declaration.PreviousSessionToken)
	var replacedSessionID string
	if previous != nil {
		replacedSessionID = previous.ID
	}
	token, err := s.sessionStore.CreateSession(r.Context(), key, session, replacedSessionID)
	if errors.Is(err, ErrTooManyRelaySessions) {
		log.Info(r.Context(), "refusing a relay session over the limit",
			"connectionID", key.ConnectionID,
			"subscriptionID", key.SubscriptionID)
		http.Error(w, "too many relay sessions", http.StatusTooManyRequests)
		return
	}
	if err != nil {
		log.Error(r.Context(), "failed to create a relay session", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	if previous != nil {
		if err := s.sessionStore.EndSession(r.Context(), previous.ID); err != nil {
			log.Info(r.Context(), "could not remove a replaced relay session", "error", err)
		}
	}

	log.Info(r.Context(), "relay session created",
		"connectionID", key.ConnectionID,
		"subscriptionID", key.SubscriptionID,
		"tokenLabel", key.Label,
		"sessionID", session.ID,
		"tools", len(tools))

	writeJSON(w, r, http.StatusOK, &sessionResponse{
		SessionToken:        token,
		HeartbeatIntervalMS: s.heartbeat().Milliseconds(),
	})
}

// previousSession returns the session a relay is replacing, or nil.
//
// Replacing is opportunistic rather than guaranteed: a session nothing hands up
// expires on its own. A token created with a different key is ignored in
// silence, so handing one up tells the caller nothing.
func (s *McpTunnelEndpoints) previousSession(ctx context.Context, key *TunnelKey, token string) *RelaySession {
	if token == "" {
		return nil
	}
	id, secret, err := ParseRelaySessionToken(token)
	if err != nil {
		return nil
	}
	previous, err := s.sessionStore.ResolveSession(ctx, id, secret)
	if err != nil || previous.TunnelKeyID != key.ID {
		return nil
	}
	return previous
}

// handleDeleteSession ends a session immediately, which is what a relay does on
// a clean shutdown.
func (s *McpTunnelEndpoints) handleDeleteSession(w http.ResponseWriter, r *http.Request, session *RelaySession) {
	if err := s.sessionStore.EndSession(r.Context(), session.ID); err != nil {
		log.Error(r.Context(), "failed to end a relay session", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	log.Info(r.Context(), "relay session closed",
		"connectionID", session.ConnectionID,
		"subscriptionID", session.SubscriptionID,
		"sessionID", session.ID)
	w.WriteHeader(http.StatusNoContent)
}

// Event names on the session's event stream.
const (
	EventHeartbeat  = "heartbeat"
	EventTerminated = "terminated"
)

// handleEvents holds the stream that keeps a session alive while the relay is
// too busy to poll, and says when the session is over.
func (s *McpTunnelEndpoints) handleEvents(w http.ResponseWriter, r *http.Request, session *RelaySession) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	stream := &eventStream{w: w, rc: http.NewResponseController(w)}
	if err := stream.send(EventHeartbeat, struct{}{}); err != nil {
		return
	}

	t := time.NewTicker(s.heartbeat())
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}

		// Revocation lands here, on a relay that may not be polling at all. The
		// engine does not have to terminate a connection for a withdrawn
		// credential to take effect, which databases and brokers rightly do not
		// do either.
		valid, err := s.keyStore.IsTunnelKeyValid(r.Context(), session.TunnelKeyID)
		if err != nil {
			log.Error(r.Context(), "failed to recheck a tunnel key", "error", err)
			return
		}
		if !valid {
			log.Info(r.Context(), "terminating a relay session whose key is no longer valid",
				"connectionID", session.ConnectionID, "subscriptionID", session.SubscriptionID)
			_ = stream.send(EventTerminated, struct{}{})
			if err := s.sessionStore.EndSession(r.Context(), session.ID); err != nil {
				log.Error(r.Context(), "failed to end a terminated relay session", "error", err)
			}
			return
		}

		// Each beat also says the relay is still there, which is what keeps a
		// session alive while the relay is too busy to poll.
		if err := s.sessionStore.TouchSession(r.Context(), session.ID); err != nil {
			if !errors.Is(err, ErrRelaySessionGone) {
				log.Error(r.Context(), "failed to keep a relay session alive", "error", err)
			}
			return
		}

		if err := stream.send(EventHeartbeat, struct{}{}); err != nil {
			return
		}
	}
}

// tunnelEnvelope is a queued message on its way to a relay.
type tunnelEnvelope struct {
	// Receipt authorizes completing, renewing or releasing this delivery. It is a
	// credential and must not be logged.
	Receipt string `json:"receipt"`

	// ConversationID is informational. The engine never reads it back; a relay
	// uses it only to tell running instances apart.
	ConversationID string `json:"conversation_id,omitempty"`

	// LeaseMS is how long this delivery is held. The engine's own clock started
	// slightly earlier, so a relay treats it as running from when the response
	// arrived.
	LeaseMS int64 `json:"lease_ms"`

	// Request is the JSON-RPC request to serve. Only requests are delivered.
	Request json.RawMessage `json:"request"`
}

// handleWork delivers at most one message, or reports that there is none.
func (s *McpTunnelEndpoints) handleWork(w http.ResponseWriter, r *http.Request, session *RelaySession) {
	lease, ok := readMilliseconds(w, r, "lease_ms", minLease, maxLease)
	if !ok {
		return
	}
	held, ok := readWait(w, r)
	if !ok {
		return
	}
	if !lease.HasValue() {
		lease = optional.Of(defaultLease)
	}

	// A revoked key stops work being claimed even by a relay whose stream is
	// down. The relay finds out the same way it would find out about any ended
	// session, and creating another one tells it why.
	valid, err := s.keyStore.IsTunnelKeyValid(r.Context(), session.TunnelKeyID)
	if err != nil {
		log.Error(r.Context(), "failed to recheck a tunnel key", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !valid {
		if err := s.sessionStore.EndSession(r.Context(), session.ID); err != nil {
			log.Error(r.Context(), "failed to end a relay session whose key is no longer valid", "error", err)
		}
		http.Error(w, "the session is gone", http.StatusUnauthorized)
		return
	}

	subscription, err := s.subscription(r.Context(), session)
	if err != nil {
		log.Error(r.Context(), "failed to resolve the subscription for a relay session", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// The hashes are this session's own declaration, not the subscription's.
	// A relay is only ever offered a call built from a definition it declared,
	// which is what makes it safe for an older relay to keep serving during a
	// deploy that changed a tool.
	delivered, err := s.take(r.Context(), session, subscription, lease, held)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		log.Error(r.Context(), "failed to take a queued request", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if delivered == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	writeJSON(w, r, http.StatusOK, &tunnelEnvelope{
		Receipt:        delivered.Receipt,
		ConversationID: delivered.Request.ConversationID,
		LeaseMS:        lease.Value().Milliseconds(),
		Request:        delivered.Request.Message,
	})
}

// take waits for one message, reporting nil when the wait elapsed with nothing
// to do.
func (s *McpTunnelEndpoints) take(
	ctx context.Context,
	session *RelaySession,
	subscription *Subscription,
	lease optional.Optional[time.Duration],
	wait time.Duration,
) (*DeliveredRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()

	delivered, err := s.requestStore.TakeOutboundRequest(ctx, session.ConnectionID, subscription, session.ToolHashes, session.Capabilities, lease)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, nil
		}
		return nil, err
	}
	return delivered, nil
}

// handleResponse takes a relay's reply, ending the delivery.
func (s *McpTunnelEndpoints) handleResponse(w http.ResponseWriter, r *http.Request, receipt string) {
	var envelope struct {
		Response json.RawMessage `json:"response"`
	}
	if !decodeBody(w, r, maxResponseBytes, "response", &envelope) {
		return
	}
	if _, err := sdkjsonrpc.DecodeMessage(envelope.Response); err != nil {
		http.Error(w, "the response is not a JSON-RPC message", http.StatusBadRequest)
		return
	}

	err := s.requestStore.CompleteRequest(r.Context(), receipt, &QueueRequest{Message: envelope.Response})
	if s.reportReceiptError(w, r, "record a response", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRenewLease sets a delivery's deadline to now plus the lease asked for.
func (s *McpTunnelEndpoints) handleRenewLease(w http.ResponseWriter, r *http.Request, receipt string) {
	lease, ok := readMilliseconds(w, r, "lease_ms", minLease, maxLease)
	if !ok {
		return
	}
	if !lease.HasValue() {
		lease = optional.Of(defaultLease)
	}

	err := s.requestStore.ExtendRequestLease(r.Context(), receipt, lease)
	if s.reportReceiptError(w, r, "renew a lease", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleReleaseLease returns a delivery to the queue now, rather than when its
// lease would have expired.
//
// Releasing is its own verb so that a renewal computed as some fraction of a
// remaining interval can never round down into giving the work away.
func (s *McpTunnelEndpoints) handleReleaseLease(w http.ResponseWriter, r *http.Request, receipt string) {
	err := s.requestStore.ReleaseRequest(r.Context(), receipt)
	if s.reportReceiptError(w, r, "release a request", err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reportReceiptError answers a failed receipt operation, reporting true when it
// has written a response.
//
// A receipt that matches nothing is 409 rather than 404, uniformly and whatever
// the reason. Once a delivery is over the engine keeps no record of the receipt
// that ended it, so it cannot tell a consumed receipt from one that never
// existed — and the only way a relay comes to hold one is by being given it, so
// "this delivery is over" is the honest answer to every case.
func (s *McpTunnelEndpoints) reportReceiptError(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrUnknownReceipt):
		http.Error(w, "this delivery is over", http.StatusConflict)
		return true
	default:
		log.Error(r.Context(), "failed to "+what, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return true
	}
}

func (s *McpTunnelEndpoints) subscription(ctx context.Context, session *RelaySession) (*Subscription, error) {
	subscriptions, err := s.subscriptionStore.GetSubscriptions(ctx, session.ConnectionID)
	if err != nil {
		return nil, err
	}
	for _, sub := range subscriptions {
		if sub.ID == session.SubscriptionID {
			return sub, nil
		}
	}
	return nil, fmt.Errorf("subscription %s is not configured on connection %s", session.SubscriptionID, session.ConnectionID)
}

// readWait reads how long the engine may hold this poll open.
//
// A wait past the cap is shortened, and one under minWait is lengthened, rather
// than refused. The engine may answer sooner than asked whatever a relay names,
// so a relay has to handle an empty answer at any time regardless — which makes
// shortening one the honest thing to do, and refusing it pedantry. A relay
// asking for less than minWait gets work as soon as it is queued either way.
func readWait(w http.ResponseWriter, r *http.Request) (time.Duration, bool) {
	param := r.URL.Query().Get("wait_ms")
	if param == "" {
		return defaultWait, true
	}
	ms, err := strconv.ParseInt(param, 10, 64)
	if err != nil || ms < 0 {
		http.Error(w, "wait_ms must be a whole number of milliseconds, and not negative", http.StatusBadRequest)
		return 0, false
	}
	wait := time.Duration(ms) * time.Millisecond
	return min(max(wait, minWait), maxWait), true
}

// readMilliseconds reads a duration parameter. Durations are integer
// milliseconds throughout, so there is no grammar to disagree about.
func readMilliseconds(w http.ResponseWriter, r *http.Request, name string, low, high time.Duration) (optional.Optional[time.Duration], bool) {
	var none optional.Optional[time.Duration]

	param := r.URL.Query().Get(name)
	if param == "" {
		return none, true
	}
	ms, err := strconv.ParseInt(param, 10, 64)
	if err != nil {
		http.Error(w, name+" must be a whole number of milliseconds", http.StatusBadRequest)
		return none, false
	}

	d := time.Duration(ms) * time.Millisecond
	if d < low || d > high {
		http.Error(w, fmt.Sprintf("%s must be between %d and %d", name, low.Milliseconds(), high.Milliseconds()), http.StatusBadRequest)
		return none, false
	}
	return optional.Of(d), true
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		log.Error(r.Context(), "failed to encode a tunnel response", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// eventStream writes server-sent events.
//
// Nothing here blocks on a busy relay: the stream carries heartbeats and the one
// message saying the session is over, and a relay declines work by not asking
// for it rather than by not reading.
type eventStream struct {
	w  io.Writer
	rc *http.ResponseController
}

func (s *eventStream) send(name string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to encode a %s event: %w", name, err)
	}
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, data); err != nil {
		return err
	}
	return s.rc.Flush()
}
