package bedrock

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	runtimetypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

// clientCall makes one request with one client of the provider.
type clientCall struct {
	name string
	do   func(ctx context.Context, p bedrockProvider, c *ModelProviderConfig) error
}

var (
	controlCall = clientCall{"control", func(ctx context.Context, p bedrockProvider, c *ModelProviderConfig) error {
		_, err := p.controlClient(c).ListFoundationModels(ctx, &bedrock.ListFoundationModelsInput{})
		return err
	}}
	runtimeCall = clientCall{"runtime", func(ctx context.Context, p bedrockProvider, c *ModelProviderConfig) error {
		_, err := p.runtimeClient(c).Converse(ctx, &bedrockruntime.ConverseInput{
			ModelId: aws.String("amazon.nova-micro-v1:0"),
			Messages: []runtimetypes.Message{{
				Role:    runtimetypes.ConversationRoleUser,
				Content: []runtimetypes.ContentBlock{&runtimetypes.ContentBlockMemberText{Value: "hi"}},
			}},
		})
		return err
	}}
	anthropicCall = clientCall{"anthropic", func(ctx context.Context, p bedrockProvider, c *ModelProviderConfig) error {
		client := p.anthropicClient(c)
		_, err := client.Messages.New(ctx, anthropicsdk.MessageNewParams{
			Model:     "anthropic.claude-sonnet-4-5-20250929-v1:0",
			MaxTokens: 1,
			Messages:  []anthropicsdk.MessageParam{anthropicsdk.NewUserMessage(anthropicsdk.NewTextBlock("hi"))},
		})
		return err
	}}
	allCalls = []clientCall{controlCall, runtimeCall, anthropicCall}
)

// authorizations makes each call against an httptest TLS server. It returns
// the Authorization header of each request, by client name.
func authorizations(t *testing.T, c *ModelProviderConfig, calls ...clientCall) map[string]string {
	t.Helper()
	var (
		mu   sync.Mutex
		auth string
		hit  bool
	)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth, hit = r.Header.Get("Authorization"), true
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/foundation-models":
			w.Write([]byte(`{"modelSummaries":[]}`))
		case strings.HasSuffix(r.URL.Path, "/converse"):
			w.Write([]byte(`{"output":{"message":{"role":"assistant","content":[{"text":"hi"}]}},"stopReason":"end_turn","usage":{"inputTokens":1,"outputTokens":1,"totalTokens":2},"metrics":{"latencyMs":1}}`))
		case strings.HasSuffix(r.URL.Path, "/invoke"):
			w.Write([]byte(`{"id":"msg","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := bedrockProvider{endpoint: srv.URL, httpClient: srv.Client()}
	ctx := context.Background()
	got := map[string]string{}
	for _, call := range calls {
		mu.Lock()
		auth, hit = "", false
		mu.Unlock()
		if err := call.do(ctx, p, c); err != nil {
			t.Fatalf("%s client: %v", call.name, err)
		}
		mu.Lock()
		if !hit {
			t.Fatalf("%s client: the request did not reach the test server", call.name)
		}
		got[call.name] = auth
		mu.Unlock()
	}
	return got
}

func apiKeyConfig() *ModelProviderConfig {
	return &ModelProviderConfig{Region: "us-east-2", APIKey: "k"}
}

func staticKeysConfig() *ModelProviderConfig {
	return &ModelProviderConfig{
		Region:     "us-east-2",
		StaticKeys: &StaticKeysConfig{AccessKeyID: "AKIATEST", SecretAccessKey: "secret"},
	}
}

func TestAuthorization(t *testing.T) {
	cases := []struct {
		name       string
		env        string
		config     *ModelProviderConfig
		calls      []clientCall
		wantBearer bool
	}{
		{"an API key is a bearer token", "", apiKeyConfig(), allCalls, true},
		{"static keys sign with SigV4", "", staticKeysConfig(), allCalls, false},
		{"the bearer token in the environment does not reach an API key request", "from-env", apiKeyConfig(), allCalls, true},
		// The Anthropic SDK reads the variable for a config without a bearer
		// token provider, so only the AWS clients keep it out of a static-keys
		// request.
		{"the bearer token in the environment does not reach an AWS client with static keys", "from-env", staticKeysConfig(), []clientCall{controlCall, runtimeCall}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(BearerTokenEnv, tc.env)
			for name, auth := range authorizations(t, tc.config, tc.calls...) {
				if tc.wantBearer && auth != "Bearer k" {
					t.Errorf("%s client: Authorization %q, want %q", name, auth, "Bearer k")
				}
				if !tc.wantBearer && !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKIATEST/") {
					t.Errorf("%s client: Authorization %q is not a SigV4 signature with the access key", name, auth)
				}
			}
		})
	}
}

// The binary sets no httpClient. Then all AWS clients of all configs use one
// HTTP client, so they share one pool of connections.
func TestTheAWSClientsShareOneHTTPClient(t *testing.T) {
	p := bedrockProvider{}
	clients := []aws.HTTPClient{
		p.controlClient(apiKeyConfig()).Options().HTTPClient,
		p.controlClient(staticKeysConfig()).Options().HTTPClient,
		p.runtimeClient(apiKeyConfig()).Options().HTTPClient,
		p.runtimeClient(staticKeysConfig()).Options().HTTPClient,
	}
	for i, client := range clients {
		if client != sharedAWSHTTPClient {
			t.Errorf("client %d uses %p, want the shared client %p", i, client, sharedAWSHTTPClient)
		}
	}
}

// The Anthropic SDK bounds the wait for response headers on its own clients.
// The Claude client has the same bound, on a clone of the default transport.
func TestTheClaudeHTTPClientBoundsTheWaitForResponseHeaders(t *testing.T) {
	transport, ok := sharedClaudeHTTPClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T, want *http.Transport", sharedClaudeHTTPClient.Transport)
	}
	if http.RoundTripper(transport) == http.DefaultTransport {
		t.Error("the client changes http.DefaultTransport, want a clone")
	}
	if transport.ResponseHeaderTimeout != 10*time.Minute {
		t.Errorf("ResponseHeaderTimeout = %v, want 10m", transport.ResponseHeaderTimeout)
	}
}
