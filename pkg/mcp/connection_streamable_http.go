package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/oauthex"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/httptransport"
	"github.com/partite-ai/mesh/pkg/log"
)

// UnauthorizedError reports that a server was reached and refused the
// authorization the connection carries, as distinct from a failure to reach it at
// all. Recover it with errors.As.
type UnauthorizedError struct {
	// StatusCode is what the server refused with: 401 when it asked to be
	// authenticated to, 403 when it accepted the credentials and refused the
	// request anyway, which usually means a missing permission.
	StatusCode int

	// Err is the underlying failure, which carries transport detail worth logging
	// and not worth showing to a user.
	Err error
}

func (e *UnauthorizedError) Error() string {
	return fmt.Sprintf("the server refused the connection's authorization with status %d: %v", e.StatusCode, e.Err)
}

func (e *UnauthorizedError) Unwrap() error { return e.Err }

// StreamableHTTPConfigStore exposes the configuration behind a stored HTTP
// connection. It lets a caller vary parts of a connection — its endpoint or its
// credentials — without reconstructing the credential storage the connection
// depends on, which is what testing a proposed change to a connection needs.
type StreamableHTTPConfigStore interface {
	GetStreamableHTTPConfig(ctx context.Context, id string) (*StreamableHTTPConfig, error)
}

// StreamableHTTPConfig describes an MCP connection over the Streamable HTTP
// transport.
type StreamableHTTPConfig struct {
	ID       string
	Endpoint *url.URL

	AuthFlow AuthFlow
	// Tokens applies to the OAuth flows.
	Tokens       OAuthTokens
	RoundTripper http.RoundTripper

	// Username and Password apply to AuthFlowBasic.
	Username string
	Password string

	// HeaderName and HeaderValue apply to AuthFlowHeader.
	HeaderName  string
	HeaderValue string

	// Headers are sent on every request in addition to whatever AuthFlow adds.
	// A header the authentication already set is not replaced.
	Headers []HTTPHeader

	// EnableServerNotifications opens a standalone SSE stream so a server on a
	// revision before 2026-07-28 can push notifications such as
	// notifications/tools/list_changed. It costs one long-lived connection per
	// transport, so it is off by default; the tool list is otherwise refreshed
	// when its cache expires.
	EnableServerNotifications bool

	// Poolable says this configuration is the connection's stored one, so its
	// transport may be kept open and shared.
	//
	// It is set by the connection store and by nothing else. A configuration
	// assembled for one operation — an explore call supplying its own credentials
	// — carries credentials that are not the connection's, and sharing a transport
	// opened against those would serve later callers as whoever supplied them.
	Poolable bool
}

// poolKey identifies the configuration this connection was built from.
//
// Only a stored configuration is poolable; an ad-hoc one answers with no key
// and is never shared. The key holds a digest of the endpoint and credentials,
// so a connection whose settings changed opens a new transport, and the old
// one is closed when it has been unused for the idle timeout. OAuth tokens are not part of it: the
// transport asks for a token on every request.
func (c *streamableHTTPConnection) poolKey() string {
	if !c.poolable {
		return ""
	}
	return c.id + ":" + c.settingsDigest
}

// settingsDigest digests what a transport is opened with.
func settingsDigest(cfg *StreamableHTTPConfig) string {
	h := sha256.New()
	write := func(s string) {
		fmt.Fprintf(h, "%d:%s", len(s), s)
	}
	if cfg.Endpoint != nil {
		write(cfg.Endpoint.String())
	}
	write(strconv.Itoa(int(cfg.AuthFlow)))
	write(cfg.Username)
	write(cfg.Password)
	write(cfg.HeaderName)
	write(cfg.HeaderValue)
	for _, header := range cfg.Headers {
		write(header.Name)
		write(header.Value)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type streamableHTTPConnection struct {
	id         string
	url        *url.URL
	httpClient *http.Client
	authFlow   AuthFlow

	// oauthHandler is set for the OAuth flows. The transport asks it for a token
	// on each request and calls it again when the server rejects one.
	oauthHandler *storedTokenHandler

	enableServerNotifications bool

	// poolable says this came from the connection's stored configuration, so its
	// transport may be kept open and shared.
	poolable       bool
	settingsDigest string
}

func NewStreamableHTTPConnection(cfg StreamableHTTPConfig) *streamableHTTPConnection {
	if cfg.RoundTripper == nil {
		// The auth round trippers wrap this one unconditionally, so leaving it nil
		// would fail on the first request rather than here.
		cfg.RoundTripper = httptransport.Shared
	}

	// Configured headers are added in a transport under authentication, so a request already
	// carrying an authorization header keeps it.
	if len(cfg.Headers) > 0 {
		cfg.RoundTripper = &staticHeaderTransport{
			headers:      cfg.Headers,
			roundTripper: cfg.RoundTripper,
		}
	}

	var client *http.Client
	var oauthHandler *storedTokenHandler

	switch cfg.AuthFlow {
	case AuthFlowOAuthAuthorizationCode, AuthFlowOAuthClientCredentials:
		// Bearer tokens are supplied through the transport's OAuth handler
		// rather than baked into the HTTP client, so the transport can ask for a
		// fresh one when the server rejects a request.
		oauthHandler = newStoredTokenHandler(cfg.Tokens)
		client = &http.Client{Transport: cfg.RoundTripper}
	case AuthFlowBasic:
		client = NewBasicAuthenticationClient(cfg.Username, cfg.Password, cfg.RoundTripper)
	case AuthFlowHeader:
		client = NewHeaderAuthenticationClient(cfg.HeaderName, cfg.HeaderValue, cfg.RoundTripper)
	default:
		client = &http.Client{Transport: cfg.RoundTripper}
	}
	// Credentials and configured headers are added under the client, so they
	// are sent on every redirect. A redirect is followed only on the
	// endpoint's host, and never from https to http.
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("stopped after %d redirects", len(via))
		}
		endpoint := via[0].URL
		if req.URL.Host != endpoint.Host || (endpoint.Scheme == "https" && req.URL.Scheme != "https") {
			return fmt.Errorf("the server redirected to %s, away from its endpoint", req.URL.Redacted())
		}
		return nil
	}

	return &streamableHTTPConnection{
		id:                        cfg.ID,
		url:                       cfg.Endpoint,
		httpClient:                client,
		authFlow:                  cfg.AuthFlow,
		oauthHandler:              oauthHandler,
		enableServerNotifications: cfg.EnableServerNotifications,
		poolable:                  cfg.Poolable,
		settingsDigest:            settingsDigest(&cfg),
	}
}

var _ TestableConnection = (*streamableHTTPConnection)(nil)

func (c *streamableHTTPConnection) ID() string {
	return c.id
}

// Test verifies the connection by opening a real transport and tearing it
// down again. Probing with a bare request would report any reachable web server
// as working, since only a handshake distinguishes an MCP endpoint from a page
// that happens to answer.
func (c *streamableHTTPConnection) Test(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	transport, err := c.newTransport(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err := transport.close(ctx); err != nil {
			log.Debug(ctx, "failed to release a credential test transport", "error", err)
		}
	}()

	// start negotiates a protocol version, completes whichever handshake that
	// version requires, and checks the server exposes tools. Its error is already
	// classified, so a rejection is reported as one.
	return transport.start(ctx)
}

func (c *streamableHTTPConnection) newTransport(ctx context.Context, _ *transportRequest) (ConnectionTransport, error) {
	// The recorder lets a failed handshake report the HTTP status, which the SDK
	// surfaces only as status text.
	status := &statusRecordingRoundTripper{inner: &responseLimitRoundTripper{inner: c.httpClient.Transport}}
	httpClient := &http.Client{
		Transport:     status,
		CheckRedirect: c.httpClient.CheckRedirect,
		Jar:           c.httpClient.Jar,
		Timeout:       c.httpClient.Timeout,
	}

	transport := &sdk.StreamableClientTransport{
		Endpoint:             c.url.String(),
		HTTPClient:           httpClient,
		DisableStandaloneSSE: !c.enableServerNotifications,
	}
	if c.oauthHandler != nil {
		transport.OAuthHandler = c.oauthHandler
	}

	return newSessionTransport(transport, func(err error) error {
		if code := status.status(); code != 0 {
			return describeHandshakeFailure(
				fmt.Errorf("%w: %w", &responseStatusError{code: code}, err),
				status.offeredBearerChallenge(),
			)
		}
		if status.sawResponse.Load() {
			// The endpoint answered, but not as an MCP server. Reaching a web page
			// is the common way to get here, so say so rather than surfacing a
			// decoding error.
			return errors.WithMessage(err, "This URL answered, but not as an MCP server. Check that it is the server's MCP endpoint.")
		}
		return err
	}), nil
}

// describeHandshakeFailure classifies a failed handshake by the status the
// endpoint answered with, so a caller can tell a rejected credential from a URL
// that is not an MCP endpoint.
func describeHandshakeFailure(err error, offeredBearerChallenge bool) error {
	var statusErr *responseStatusError
	if !errors.As(err, &statusErr) {
		return err
	}

	switch statusErr.StatusCode() {
	case http.StatusUnauthorized:
		// Unambiguous: the server asked to be authenticated to.
		return &UnauthorizedError{StatusCode: statusErr.StatusCode(), Err: err}
	case http.StatusForbidden:
		// A 403 answers both an insufficient scope and a rejected Origin. Only the
		// former invites the client to authenticate.
		if offeredBearerChallenge {
			return &UnauthorizedError{StatusCode: statusErr.StatusCode(), Err: err}
		}
		return errors.WithMessage(err, "The server refused the request (status 403) without asking for credentials, so this is not an authorization problem.")
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusGone:
		// Either the URL is not an MCP endpoint at all, which is the common case,
		// or it is the withdrawn HTTP+SSE endpoint of one.
		return errors.WithMessage(err, fmt.Sprintf(
			"This URL did not accept an MCP request (status %d). Check that it is the server's MCP endpoint; if it is a deprecated HTTP+SSE endpoint, use the server's Streamable HTTP endpoint instead.",
			statusErr.StatusCode(),
		))
	}
	return err
}

// maxResponseBody bounds the body of a server's response that is not an event
// stream. The SDK reads such a body whole, and the transport undoes gzip, so
// without a bound a server could make the process hold any amount. An event
// stream stays open for the session, and the SDK bounds each of its events
// instead.
const maxResponseBody = 16 << 20

// responseLimitRoundTripper fails the read of a response body that is not an
// event stream once it passes maxResponseBody.
type responseLimitRoundTripper struct {
	inner http.RoundTripper
}

func (t *responseLimitRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	inner := t.inner
	if inner == nil {
		inner = httptransport.Shared
	}
	resp, err := inner.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mediaType != "text/event-stream" {
		resp.Body = http.MaxBytesReader(nil, resp.Body, maxResponseBody)
	}
	return resp, nil
}

// statusRecordingRoundTripper remembers the first failing HTTP status so a
// handshake error can explain it.
type statusRecordingRoundTripper struct {
	inner http.RoundTripper
	// code is the first failing status, and sawResponse records whether the
	// endpoint answered at all. Together they separate an unreachable endpoint
	// from one that answered without speaking MCP.
	code        atomic.Int64
	recorded    atomic.Bool
	sawResponse atomic.Bool
	// challenge holds the WWW-Authenticate header of the first failing response.
	challenge atomic.Value
}

func (t *statusRecordingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	inner := t.inner
	if inner == nil {
		inner = httptransport.Shared
	}
	resp, err := inner.RoundTrip(req)
	if err == nil {
		t.sawResponse.Store(true)
		if resp.StatusCode >= 400 && t.recorded.CompareAndSwap(false, true) {
			t.code.Store(int64(resp.StatusCode))
			t.challenge.Store(resp.Header.Values("WWW-Authenticate"))
		}
	}
	return resp, err
}

func (t *statusRecordingRoundTripper) status() int {
	return int(t.code.Load())
}

// offeredBearerChallenge reports whether the failing response invited the client
// to authenticate. A server that rejects a request on some other ground — an
// Origin check, which the transport requires it to answer 403 to — sends no
// challenge, and that is not a credential problem.
func (t *statusRecordingRoundTripper) offeredBearerChallenge() bool {
	headers, ok := t.challenge.Load().([]string)
	if !ok || len(headers) == 0 {
		return false
	}
	challenges, err := oauthex.ParseWWWAuthenticate(headers)
	if err != nil {
		return false
	}
	for _, challenge := range challenges {
		if challenge.Scheme == "bearer" {
			return true
		}
	}
	return false
}

type responseStatusError struct {
	code int
}

func (e *responseStatusError) Error() string {
	return fmt.Sprintf("response status error: %d", e.code)
}

func (e *responseStatusError) StatusCode() int {
	return e.code
}
