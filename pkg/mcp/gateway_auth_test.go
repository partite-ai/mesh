package mcp

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A tool call the server refuses, whose token cannot be refreshed, reports
// that the connection has to be reconnected, not the SDK's JSON-RPC error.
func TestARefusedCallThatCannotBeAuthorizedSaysToReconnect(t *testing.T) {
	server := sdk.NewServer(&sdk.Implementation{Name: "refusing", Version: "1"}, nil)
	server.AddTool(&sdk.Tool{Name: "whoami", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "you"}}}, nil
		})
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	// The server refuses the token once the session is set up.
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte(`"tools/call"`)) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		handler.ServeHTTP(w, r)
	}))
	defer refusing.Close()

	endpoint := newTokenEndpoint(t)
	endpoint.refuse.Store(true)
	client := sdk.NewClient(&sdk.Implementation{Name: "mesh", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &sdk.StreamableClientTransport{
		Endpoint:     refusing.URL,
		OAuthHandler: newHandler(t, endpoint, time.Now().Add(time.Hour)),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	_, err = session.CallTool(context.Background(), &sdk.CallToolParams{Name: "whoami"})
	if err == nil {
		t.Fatal("the refused call succeeded")
	}
	described := describeToolCallError(err)
	if !strings.Contains(described.Error(), "Reconnect this connection") || strings.Contains(described.Error(), "JSONRPC") {
		t.Errorf("described as %q, want the message to reconnect", described)
	}
}
