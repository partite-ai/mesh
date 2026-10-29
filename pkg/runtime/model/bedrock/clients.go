package bedrock

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go"
	anthropicbedrock "github.com/anthropics/anthropic-sdk-go/bedrock"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/smithy-go/auth/bearer"
)

// sharedAWSHTTPClient gives all AWS clients one connection pool.
var sharedAWSHTTPClient = awshttp.NewBuildableClient()

// sharedClaudeHTTPClient gives all Claude clients one connection pool. It has
// the settings of the default client of the Anthropic SDK.
var sharedClaudeHTTPClient = newClaudeHTTPClient()

func newClaudeHTTPClient() *http.Client {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		t = t.Clone()
		t.ResponseHeaderTimeout = 10 * time.Minute
		return &http.Client{Transport: t}
	}
	return &http.Client{Transport: http.DefaultTransport}
}

type bedrockProvider struct {
	endpoint   string
	httpClient *http.Client
}

func awsConfig(c *ModelProviderConfig) aws.Config {
	cfg := aws.Config{Region: c.Region}
	if c.APIKey != "" {
		cfg.BearerAuthTokenProvider = bearer.StaticTokenProvider{Token: bearer.Token{Value: c.APIKey}}
		cfg.AuthSchemePreference = []string{"httpBearerAuth"}
		return cfg
	}
	cfg.Credentials = credentials.NewStaticCredentialsProvider(c.StaticKeys.AccessKeyID, c.StaticKeys.SecretAccessKey, "")
	return cfg
}

func (p bedrockProvider) awsHTTPClient() aws.HTTPClient {
	if p.httpClient != nil {
		return p.httpClient
	}
	return sharedAWSHTTPClient
}

// controlClient returns a client for the Amazon Bedrock control plane.
func (p bedrockProvider) controlClient(c *ModelProviderConfig) *bedrock.Client {
	cfg := awsConfig(c)
	return bedrock.NewFromConfig(cfg, func(o *bedrock.Options) {
		// NewFromConfig replaces these with AWS_BEARER_TOKEN_BEDROCK if it is set.
		o.BearerAuthTokenProvider = cfg.BearerAuthTokenProvider
		o.AuthSchemePreference = cfg.AuthSchemePreference
		if p.endpoint != "" {
			o.BaseEndpoint = aws.String(p.endpoint)
		}
		o.HTTPClient = p.awsHTTPClient()
	})
}

// runtimeClient returns a client for bedrock-runtime.
func (p bedrockProvider) runtimeClient(c *ModelProviderConfig) *bedrockruntime.Client {
	cfg := awsConfig(c)
	return bedrockruntime.NewFromConfig(cfg, func(o *bedrockruntime.Options) {
		// NewFromConfig replaces these with AWS_BEARER_TOKEN_BEDROCK if it is set.
		o.BearerAuthTokenProvider = cfg.BearerAuthTokenProvider
		o.AuthSchemePreference = cfg.AuthSchemePreference
		if p.endpoint != "" {
			o.BaseEndpoint = aws.String(p.endpoint)
		}
		o.HTTPClient = p.awsHTTPClient()
	})
}

// anthropicClient returns an Anthropic SDK client that sends to Amazon Bedrock.
func (p bedrockProvider) anthropicClient(c *ModelProviderConfig) anthropicsdk.Client {
	httpClient := p.httpClient
	if httpClient == nil {
		httpClient = sharedClaudeHTTPClient
	}
	opts := []option.RequestOption{
		// Before WithConfig, whose middleware changes the path and signs the body.
		option.WithMiddleware(dropTopLevelCacheWithOutputSchema),
		anthropicbedrock.WithConfig(awsConfig(c)),
		option.WithHTTPClient(httpClient),
	}
	if p.endpoint != "" {
		opts = append(opts, option.WithBaseURL(p.endpoint))
	}
	return anthropicsdk.NewClient(opts...)
}

// dropTopLevelCacheWithOutputSchema removes the top-level cache_control from a
// Messages request that has output_config.format. Amazon Bedrock rejects a
// request that has both.
func dropTopLevelCacheWithOutputSchema(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/v1/messages") || req.Body == nil {
		return next(req)
	}
	raw, err := io.ReadAll(req.Body)
	req.Body.Close()
	if err != nil {
		return nil, err
	}
	setBody(req, raw)
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil {
		return next(req)
	}
	var outputConfig struct {
		Format json.RawMessage `json:"format"`
	}
	if json.Unmarshal(body["output_config"], &outputConfig) != nil || outputConfig.Format == nil {
		return next(req)
	}
	if _, ok := body["cache_control"]; !ok {
		return next(req)
	}
	delete(body, "cache_control")
	changed, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	setBody(req, changed)
	return next(req)
}

// setBody replaces the body of a request. GetBody lets the SDK send the new
// body again on a retry.
func setBody(req *http.Request, raw []byte) {
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
	req.ContentLength = int64(len(raw))
}
