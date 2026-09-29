package mcp

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestLiveServers exercises the client against public MCP servers. It covers the
// session shapes seen in the wild: servers that mint and require a session id,
// servers that mint none, and servers that also speak 2026-07-28 while still
// answering the legacy handshake.
//
// Set MCP_LIVE_TEST=1 to run it. It is skipped by default because it needs
// network access and depends on third-party availability.
func TestLiveServers(t *testing.T) {
	if os.Getenv("MCP_LIVE_TEST") != "1" {
		t.Skip("set MCP_LIVE_TEST=1 to run tests against live MCP servers")
	}

	cases := []struct {
		name           string
		endpoint       string
		expectsSession bool
	}{
		{name: "deepwiki", endpoint: "https://mcp.deepwiki.com/mcp"},
		{name: "cloudflare-docs", endpoint: "https://docs.mcp.cloudflare.com/mcp"},
		{name: "context7", endpoint: "https://mcp.context7.com/mcp"},
		{name: "huggingface", endpoint: "https://huggingface.co/mcp", expectsSession: true},
		{name: "ms-learn", endpoint: "https://learn.microsoft.com/api/mcp", expectsSession: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			endpoint, err := url.Parse(tc.endpoint)
			if err != nil {
				t.Fatalf("parse endpoint: %v", err)
			}

			conn := NewStreamableHTTPConnection(StreamableHTTPConfig{
				ID:           tc.name,
				Endpoint:     endpoint,
				AuthFlow:     AuthFlowNone,
				RoundTripper: http.DefaultTransport,
			})

			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()

			session, err := createNewSession(ctx, conn)
			if err != nil {
				t.Fatalf("createNewSession: %v", err)
			}
			defer session.destroy(ctx)

			httpSession, ok := session.(*sdkSession)
			if !ok {
				t.Fatalf("session is %T", session)
			}

			version := ""
			if result := httpSession.session.InitializeResult(); result != nil {
				version = result.ProtocolVersion
			}
			sessionID := httpSession.session.ID()
			// A server that mints a session id under the legacy handshake stops
			// doing so once the SDK negotiates 2026-07-28.
			if tc.expectsSession && sessionID == "" && version != protocolVersionModern {
				t.Errorf("server mints a session id under %s but none was captured", version)
			}
			t.Logf("negotiated version %q, session id present: %v", version, sessionID != "")

			tools, err := session.getTools(ctx)
			if err != nil {
				t.Fatalf("getTools: %v", err)
			}
			if len(tools) == 0 {
				t.Fatal("server returned no tools")
			}
			t.Logf("%d tools, first: %s", len(tools), tools[0].Name)
		})
	}
}

// TestLiveStdioServer exercises the stdio transport against the reference MCP
// server. Needs npx on PATH; gated behind MCP_LIVE_TEST=1.
func TestLiveStdioServer(t *testing.T) {
	if os.Getenv("MCP_LIVE_TEST") != "1" {
		t.Skip("set MCP_LIVE_TEST=1 to run tests against live MCP servers")
	}

	conn := NewStdioConnection(
		"everything",
		NewLocalStdioExecutor(),
		"npx",
		[]string{"-y", "@modelcontextprotocol/server-everything"},
		os.Environ(),
	)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	session, err := createNewSession(ctx, conn)
	if err != nil {
		t.Fatalf("createNewSession: %v", err)
	}
	defer session.destroy(ctx)

	tools, err := session.getTools(ctx)
	if err != nil {
		t.Fatalf("getTools: %v", err)
	}
	if len(tools) == 0 {
		t.Fatal("server returned no tools")
	}
	t.Logf("%d tools, first: %s", len(tools), tools[0].Name)

	result, err := session.callTool(ctx, &sdk.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "round trip"},
	})
	if err != nil {
		t.Fatalf("callTool: %v", err)
	}

	gateway := &Gateway{}
	callResponse, err := gateway.CreateToolCallResponse(ctx, "everything", result)
	if err != nil {
		t.Fatalf("CreateToolCallResponse: %v", err)
	}
	if len(callResponse.Output) == 0 {
		t.Fatal("tool call produced no output")
	}
	t.Logf("echo output: %v", callResponse.Output[0])
}

// TestLiveOAuthDiscovery exercises authorization server discovery against real
// protected MCP servers. It covers the cases that a URL-derived guess cannot
// reach: path-scoped resource metadata, and an authorization server on a
// different origin whose metadata is only published at the RFC 8414
// path-insertion location.
func TestLiveOAuthDiscovery(t *testing.T) {
	if os.Getenv("MCP_LIVE_TEST") != "1" {
		t.Skip("set MCP_LIVE_TEST=1 to run tests against live MCP servers")
	}

	cases := []struct {
		name         string
		endpoint     string
		wantIssuer   string
		wantAuthHost string
		wantScopes   bool
	}{
		{
			name:         "linear",
			endpoint:     "https://mcp.linear.app/mcp",
			wantIssuer:   "https://mcp.linear.app",
			wantAuthHost: "mcp.linear.app",
			wantScopes:   true,
		},
		{
			// GitHub delegates to an authorization server on another origin,
			// under a path. Deriving endpoints from the MCP URL cannot find it.
			name:         "github",
			endpoint:     "https://api.githubcopilot.com/mcp/",
			wantIssuer:   "https://github.com/login/oauth",
			wantAuthHost: "github.com",
			wantScopes:   true,
		},
		{
			name:         "sentry",
			endpoint:     "https://mcp.sentry.dev/mcp",
			wantIssuer:   "https://mcp.sentry.dev",
			wantAuthHost: "mcp.sentry.dev",
			wantScopes:   true,
		},
		{
			name:         "notion",
			endpoint:     "https://mcp.notion.com/mcp",
			wantAuthHost: "mcp.notion.com",
		},
	}

	client := NewOAuthClient(&http.Client{Timeout: 30 * time.Second}, nil, nil)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			endpoint, err := url.Parse(tc.endpoint)
			if err != nil {
				t.Fatalf("parse endpoint: %v", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()

			urls, err := client.GetAuthURLs(ctx, endpoint)
			if err != nil {
				t.Fatalf("GetAuthURLs: %v", err)
			}

			t.Logf("issuer=%q authorize=%q token=%q register=%q issParam=%v resource=%q scopes=%v",
				urls.Issuer, urls.AuthorizationEndpoint, urls.TokenEndpoint,
				urls.RegistrationEndpoint, urls.IssParameterSupported, urls.Resource, urls.Scopes)

			if tc.wantIssuer != "" && urls.Issuer != tc.wantIssuer {
				t.Errorf("issuer = %q, want %q", urls.Issuer, tc.wantIssuer)
			}
			authorizeURL, err := url.Parse(urls.AuthorizationEndpoint)
			if err != nil {
				t.Fatalf("parse authorization endpoint %q: %v", urls.AuthorizationEndpoint, err)
			}
			if authorizeURL.Host != tc.wantAuthHost {
				t.Errorf("authorization endpoint host = %q, want %q", authorizeURL.Host, tc.wantAuthHost)
			}
			if urls.TokenEndpoint == "" {
				t.Error("no token endpoint discovered")
			}
			if tc.wantScopes && len(urls.Scopes) == 0 {
				t.Error("no scopes discovered")
			}
			if urls.Resource == "" {
				t.Error("no canonical resource URI")
			}
		})
	}
}
