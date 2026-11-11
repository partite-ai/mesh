package bedrock

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go"
	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	runtimetypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// clientCall makes one request with one client of the provider.
type clientCall struct {
	name string
	do   func(ctx context.Context, p bedrockProvider, c *awsCredentials) error
}

var (
	controlCall = clientCall{"control", func(ctx context.Context, p bedrockProvider, c *awsCredentials) error {
		_, err := p.controlClient(c).ListFoundationModels(ctx, &bedrock.ListFoundationModelsInput{})
		return err
	}}
	runtimeCall = clientCall{"runtime", func(ctx context.Context, p bedrockProvider, c *awsCredentials) error {
		_, err := p.runtimeClient(c).Converse(ctx, &bedrockruntime.ConverseInput{
			ModelId: aws.String("amazon.nova-micro-v1:0"),
			Messages: []runtimetypes.Message{{
				Role:    runtimetypes.ConversationRoleUser,
				Content: []runtimetypes.ContentBlock{&runtimetypes.ContentBlockMemberText{Value: "hi"}},
			}},
		})
		return err
	}}
	anthropicCall = clientCall{"anthropic", func(ctx context.Context, p bedrockProvider, c *awsCredentials) error {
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
func authorizations(t *testing.T, c *awsCredentials, calls ...clientCall) map[string]string {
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

// apiKeyConfig and apiKeySecrets are a provider that uses an API key.
// staticKeysConfig and staticKeysSecrets are one that uses access keys.
func apiKeyConfig() *ModelProviderConfig {
	return &ModelProviderConfig{Region: "us-east-2"}
}

var apiKeySecrets = provider.GivenSecrets{APIKeySecret: []byte("k")}

func staticKeysConfig() *ModelProviderConfig {
	return &ModelProviderConfig{Region: "us-east-2", StaticKeys: &StaticKeysConfig{AccessKeyID: "AKIATEST"}}
}

var staticKeysSecrets = provider.GivenSecrets{SecretAccessKeySecret: []byte("secret")}

// apiKeyCredentials and staticKeysCredentials are what the two providers
// sign with.
func apiKeyCredentials() *awsCredentials {
	return &awsCredentials{region: "us-east-2", apiKey: "k"}
}

func staticKeysCredentials() *awsCredentials {
	return &awsCredentials{region: "us-east-2", accessKeyID: "AKIATEST", secretAccessKey: "secret"}
}

func TestAuthorization(t *testing.T) {
	cases := []struct {
		name       string
		env        string
		creds      *awsCredentials
		calls      []clientCall
		wantBearer bool
	}{
		{"an API key is a bearer token", "", apiKeyCredentials(), allCalls, true},
		{"static keys sign with SigV4", "", staticKeysCredentials(), allCalls, false},
		{"the bearer token in the environment does not reach an API key request", "from-env", apiKeyCredentials(), allCalls, true},
		{"the bearer token in the environment does not reach a static-keys request", "from-env", staticKeysCredentials(), allCalls, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AWS_BEARER_TOKEN_BEDROCK", tc.env)
			for name, auth := range authorizations(t, tc.creds, tc.calls...) {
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

// authorize signs the request after the middleware of the Anthropic SDK
// changes it. The test server signs the request that arrives again and gets the same
// signature.
func TestTheSigV4SignatureOfAClaudeRequestMatchesTheRequestThatArrives(t *testing.T) {
	t.Setenv("AWS_BEARER_TOKEN_BEDROCK", "")
	var got, want string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		got = r.Header.Get("Authorization")
		want = resign(t, r, body)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"msg","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer srv.Close()

	p := bedrockProvider{endpoint: srv.URL, httpClient: srv.Client()}
	if err := anthropicCall.do(context.Background(), p, staticKeysCredentials()); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("Authorization %q, want %q", got, want)
	}
}

// resign signs a copy of r that has only the headers that r names as signed,
// at the time of r, with the keys of staticKeysCredentials.
func resign(t *testing.T, r *http.Request, body []byte) string {
	t.Helper()
	_, signed, _ := strings.Cut(r.Header.Get("Authorization"), "SignedHeaders=")
	signed, _, _ = strings.Cut(signed, ",")
	at, err := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	if err != nil {
		t.Fatalf("X-Amz-Date: %v", err)
	}
	req, err := http.NewRequest(r.Method, "https://"+r.Host+r.URL.RequestURI(), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range strings.Split(signed, ";") {
		if name != "host" && name != "content-length" {
			req.Header.Set(name, r.Header.Get(name))
		}
	}
	keys := staticKeysCredentials()
	hash := sha256.Sum256(body)
	creds := aws.Credentials{AccessKeyID: keys.accessKeyID, SecretAccessKey: keys.secretAccessKey}
	if err := v4.NewSigner().SignHTTP(context.Background(), creds, req, hex.EncodeToString(hash[:]), "bedrock", "us-east-2", at); err != nil {
		t.Fatal(err)
	}
	return req.Header.Get("Authorization")
}

// The binary sets no httpClient. Then all AWS clients of all configs use one
// HTTP client, so they share one pool of connections.
func TestTheAWSClientsShareOneHTTPClient(t *testing.T) {
	p := bedrockProvider{}
	clients := []aws.HTTPClient{
		p.controlClient(apiKeyCredentials()).Options().HTTPClient,
		p.controlClient(staticKeysCredentials()).Options().HTTPClient,
		p.runtimeClient(apiKeyCredentials()).Options().HTTPClient,
		p.runtimeClient(staticKeysCredentials()).Options().HTTPClient,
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
