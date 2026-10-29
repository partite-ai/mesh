package bedrock

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

const (
	novaProfileARN   = "arn:aws:bedrock:us-east-2:123456789012:application-inference-profile/flgurbu9ex2c"
	claudeProfileARN = "arn:aws:bedrock:us-east-2:123456789012:application-inference-profile/opus46copy01"
)

// applicationProfiles are the GetInferenceProfile responses, by ARN.
var applicationProfiles = map[string]string{
	novaProfileARN: `{"inferenceProfileArn":"` + novaProfileARN + `","inferenceProfileId":"flgurbu9ex2c","inferenceProfileName":"nova-copy","status":"ACTIVE","type":"APPLICATION","models":[
		{"modelArn":"arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-2-lite-v1:0"},
		{"modelArn":"arn:aws:bedrock:us-east-2::foundation-model/amazon.nova-2-lite-v1:0"},
		{"modelArn":"arn:aws:bedrock:us-west-2::foundation-model/amazon.nova-2-lite-v1:0"}]}`,
	claudeProfileARN: `{"inferenceProfileArn":"` + claudeProfileARN + `","inferenceProfileId":"opus46copy01","inferenceProfileName":"opus-copy","status":"ACTIVE","type":"APPLICATION","models":[
		{"modelArn":"arn:aws:bedrock:::foundation-model/anthropic.claude-opus-4-6-v1"},
		{"modelArn":"arn:aws:bedrock:us-east-2::foundation-model/anthropic.claude-opus-4-6-v1"}]}`,
}

const systemProfilesPage = `{"inferenceProfileSummaries":[
	{"inferenceProfileId":"us.amazon.nova-2-lite-v1:0","type":"SYSTEM_DEFINED","models":[
		{"modelArn":"arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-2-lite-v1:0"},
		{"modelArn":"arn:aws:bedrock:us-east-2::foundation-model/amazon.nova-2-lite-v1:0"},
		{"modelArn":"arn:aws:bedrock:us-west-2::foundation-model/amazon.nova-2-lite-v1:0"}]},
	{"inferenceProfileId":"global.anthropic.claude-opus-4-6-v1","type":"SYSTEM_DEFINED","models":[
		{"modelArn":"arn:aws:bedrock:::foundation-model/anthropic.claude-opus-4-6-v1"},
		{"modelArn":"arn:aws:bedrock:us-east-2::foundation-model/anthropic.claude-opus-4-6-v1"}]}]}`

// serveProfiles answers GetInferenceProfile from applicationProfiles.
func serveProfiles(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := applicationProfiles[strings.TrimPrefix(r.URL.Path, "/inference-profiles/")]
		if !ok {
			t.Errorf("unexpected profile %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(body))
	}
}

func requireResolveError(t *testing.T, err error, arn string) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error")
	}
	if prefix := "resolve application inference profile " + arn + ": "; !strings.HasPrefix(err.Error(), prefix) {
		t.Errorf("error %q does not start with %q", err, prefix)
	}
}

func TestResolve(t *testing.T) {
	cases := []struct {
		name      string
		id        string
		want      string
		wantCalls int32
	}{
		{"foundation model", "amazon.nova-lite-v1:0", "amazon.nova-lite-v1:0", 0},
		{"Claude system profile", "us.anthropic.claude-sonnet-4-6", "us.anthropic.claude-sonnet-4-6", 0},
		{"Cohere system profile", "us.cohere.embed-v4:0", "us.cohere.embed-v4:0", 0},
		{"application profile", novaProfileARN, "us.amazon.nova-2-lite-v1:0", 2},
		{"Claude application profile", claudeProfileARN, "global.anthropic.claude-opus-4-6-v1", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, calls := controlPlane(t, nil, nil)
			got, err := p.resolve(context.Background(), apiKeyConfig(), tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if n := calls.Load(); n != tc.wantCalls {
				t.Errorf("%d calls, want %d", n, tc.wantCalls)
			}
		})
	}
}

func TestASecondResolutionUsesTheCache(t *testing.T) {
	p, calls := controlPlane(t, nil, nil)
	c := apiKeyConfig()
	for range 2 {
		if _, err := p.resolve(context.Background(), c, novaProfileARN); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("%d calls, want 2 (one get and one list)", n)
	}
}

func TestAFailedResolutionIsNotCached(t *testing.T) {
	var denied atomic.Bool
	denied.Store(true)
	p, _ := controlPlane(t, func(w http.ResponseWriter, r *http.Request) {
		if denied.Swap(false) {
			w.Header().Set("X-Amzn-Errortype", "AccessDeniedException")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"message":"access denied"}`))
			return
		}
		serveProfiles(t)(w, r)
	}, nil)
	c := apiKeyConfig()

	_, err := p.resolve(context.Background(), c, novaProfileARN)
	requireResolveError(t, err, novaProfileARN)

	got, err := p.resolve(context.Background(), c, novaProfileARN)
	if err != nil {
		t.Fatalf("second resolution: %v", err)
	}
	if got != "us.amazon.nova-2-lite-v1:0" {
		t.Errorf("got %q, want us.amazon.nova-2-lite-v1:0", got)
	}
}

// Two configs with the same access key ID and another secret access key are
// two credentials. A lookup for one does not serve the other.
func TestAnotherConfigDoesNotShareTheCache(t *testing.T) {
	cases := []struct {
		name    string
		configs []*ModelProviderConfig
	}{
		{"API key", []*ModelProviderConfig{
			{Region: "us-east-2", APIKey: "org-a-key"},
			{Region: "us-east-2", APIKey: "org-b-key"},
		}},
		{"secret access key", []*ModelProviderConfig{
			{Region: "us-east-2", StaticKeys: &StaticKeysConfig{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "secret-a"}},
			{Region: "us-east-2", StaticKeys: &StaticKeysConfig{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "secret-b"}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, calls := controlPlane(t, nil, nil)
			for _, c := range tc.configs {
				if _, err := p.resolve(context.Background(), c, novaProfileARN); err != nil {
					t.Fatal(err)
				}
			}
			if n := calls.Load(); n != 4 {
				t.Errorf("%d calls, want 4 (one get and one list for each config)", n)
			}
		})
	}
}

func TestAnApplicationProfileWithNoModelsFailsToResolve(t *testing.T) {
	p, _ := controlPlane(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"inferenceProfileArn":"` + novaProfileARN + `","type":"APPLICATION","models":[]}`))
	}, nil)
	_, err := p.resolve(context.Background(), apiKeyConfig(), novaProfileARN)
	requireResolveError(t, err, novaProfileARN)
}

func TestAnotherKindOfARNIsRejected(t *testing.T) {
	p, calls := controlPlane(t, nil, nil)
	const arn = "arn:aws:bedrock:us-east-2:123456789012:provisioned-model/abc123"
	_, err := p.resolve(context.Background(), apiKeyConfig(), arn)
	want := arn + " is not an application inference profile ARN; Amazon Bedrock accepts only application inference profile ARNs"
	if err == nil || err.Error() != want {
		t.Errorf("error %v, want %q", err, want)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("%d calls, want none", n)
	}
}

func TestTheResolutionCacheDropsItsOldestEntryWhenFull(t *testing.T) {
	cache := newProfileCache(2)
	keys := [][32]byte{{1}, {2}, {3}}
	for i, k := range keys {
		cache.put(k, fmt.Sprint(i))
	}
	if _, ok := cache.get(keys[0]); ok {
		t.Error("the oldest entry is still in the cache")
	}
	for _, k := range keys[1:] {
		if _, ok := cache.get(k); !ok {
			t.Errorf("entry %v is not in the cache", k[0])
		}
	}
}

func probeRegistry(p bedrockProvider) *provider.Registry {
	r := provider.NewRegistry()
	provider.RegisterIn(r, p)
	return r
}

// A run-time caller retries a transient error.
func TestALookupThrottleIsARateLimitAndAServerErrorIsAProviderError(t *testing.T) {
	profile := &model.ProfileConfig{Model: claudeProfileARN, MaxTokens: optional.Of(16)}
	cases := []struct {
		status    int
		errorType string
	}{
		{http.StatusTooManyRequests, "ThrottlingException"},
		{http.StatusInternalServerError, "InternalServerException"},
	}
	for _, tc := range cases {
		t.Run(tc.errorType, func(t *testing.T) {
			p := awsErrorServer(t, tc.status, tc.errorType)
			_, err := p.NewModel(context.Background(), apiKeyConfig(), profile, model.ModelOptions{})
			requireResolveError(t, err, claudeProfileARN)
			var rateLimit *model.RateLimitError
			var providerErr *model.ProviderError
			if tc.status == http.StatusTooManyRequests {
				if !errors.As(err, &rateLimit) {
					t.Fatalf("got %v (%T), want a rate limit error", err, err)
				}
				if !rateLimit.RetryAt().After(time.Now()) {
					t.Errorf("retry at %v, want a time in the future", rateLimit.RetryAt())
				}
			} else if !errors.As(err, &providerErr) {
				t.Errorf("got %v (%T), want a provider error", err, err)
			}
		})
	}
}

// blockedLookup returns a handler for GetInferenceProfile that holds each call
// until release closes. started gets one value for each call.
func blockedLookup(t *testing.T, release <-chan struct{}) (http.HandlerFunc, <-chan struct{}) {
	profiles := serveProfiles(t)
	started := make(chan struct{}, 8)
	return func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-release
		profiles(w, r)
	}, started
}

type resolution struct {
	id  string
	err error
}

func resolveAsync(p bedrockProvider, ctx context.Context) <-chan resolution {
	done := make(chan resolution, 1)
	go func() {
		id, err := p.resolve(ctx, apiKeyConfig(), novaProfileARN)
		done <- resolution{id, err}
	}()
	return done
}

// handlerTransport runs a handler in memory, so that the test needs no
// network and runs inside a synctest bubble.
type handlerTransport struct{ h http.Handler }

func (t handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	t.h.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func TestConcurrentColdResolutionsMakeOneLookUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resolutions = newProfileCache(resolveCacheSize)
		release := make(chan struct{})
		getProfile, started := blockedLookup(t, release)
		p := bedrockProvider{endpoint: "https://bedrock.test", httpClient: &http.Client{Transport: handlerTransport{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/inference-profiles" {
				w.Write([]byte(systemProfilesPage))
				return
			}
			getProfile(w, r)
		})}}}
		var pending []<-chan resolution
		for range 8 {
			pending = append(pending, resolveAsync(p, context.Background()))
		}
		synctest.Wait()
		if n := len(started); n != 1 {
			t.Errorf("%d GetInferenceProfile calls, want 1", n)
		}
		close(release)
		for _, done := range pending {
			if r := <-done; r.err != nil {
				t.Error(r.err)
			}
		}
	})
}

// A caller that cancels stops waiting, while the lookup goes on for the other
// callers.
func TestACanceledFollowerStopsWaitingForTheLookup(t *testing.T) {
	release := make(chan struct{})
	handler, started := blockedLookup(t, release)
	p, _ := controlPlane(t, handler, nil)
	leader := resolveAsync(p, context.Background())
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	follower := resolveAsync(p, ctx)
	cancel()
	select {
	case r := <-follower:
		if !errors.Is(r.err, context.Canceled) {
			t.Errorf("follower got %v, want a context canceled error", r.err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the canceled follower still waits for the lookup")
	}
	close(release)
	if r := <-leader; r.err != nil {
		t.Errorf("leader got %v, want the resolved model", r.err)
	}
}

func TestACanceledLeaderDoesNotFailAFollower(t *testing.T) {
	release := make(chan struct{})
	handler, started := blockedLookup(t, release)
	p, _ := controlPlane(t, handler, nil)
	ctx, cancel := context.WithCancel(context.Background())
	leader := resolveAsync(p, ctx)
	<-started
	follower := resolveAsync(p, context.Background())
	cancel()
	if r := <-leader; !errors.Is(r.err, context.Canceled) {
		t.Errorf("leader got %v, want a context canceled error", r.err)
	}
	close(release)
	select {
	case r := <-follower:
		if r.err != nil || r.id != "us.amazon.nova-2-lite-v1:0" {
			t.Errorf("follower got %+v, want the base model ID", r)
		}
	case <-time.After(5 * time.Second):
		t.Error("the follower never got a result")
	}
}
