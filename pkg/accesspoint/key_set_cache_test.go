package accesspoint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwk"
)

// issuerStub serves a key set over an in-memory transport, or fails while
// down is set.
type issuerStub struct {
	set     jwk.Set
	down    atomic.Bool
	fetches atomic.Int32
	// release, when set, holds every fetch until it is closed.
	release chan struct{}
}

func (s *issuerStub) RoundTrip(r *http.Request) (*http.Response, error) {
	s.fetches.Add(1)
	if s.release != nil {
		<-s.release
	}
	if s.down.Load() {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
	}
	body, err := json.Marshal(s.set)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

const stubURL = "https://idp.example/jwks"

// While an issuer can't be reached, the last key set it served is used, and
// it is fetched again only after keySetRetryAfter. Past keySetMaxStaleAge the
// old set is no longer trusted.
func TestKeySetCacheUsesTheLastSetWhileTheIssuerIsDown(t *testing.T) {
	_, public := rsaKeys(t, "k1")
	stub := &issuerStub{set: public}
	cache := newKeySetCache(&http.Client{Transport: stub})
	ctx := context.Background()

	if _, err := cache.keySet(ctx, stubURL, "k1", epoch); err != nil {
		t.Fatal(err)
	}
	stub.down.Store(true)

	for _, step := range []struct {
		after       time.Duration
		wantFetches int32
		wantSet     bool
	}{
		{2 * time.Hour, 2, true},
		{2*time.Hour + 30*time.Second, 2, true},
		{2*time.Hour + 2*time.Minute, 3, true},
		{25 * time.Hour, 4, false},
	} {
		set, err := cache.keySet(ctx, stubURL, "k1", epoch.Add(step.after))
		if got := stub.fetches.Load(); got != step.wantFetches {
			t.Errorf("after %s: fetches = %d, want %d", step.after, got, step.wantFetches)
		}
		if (set != nil) != step.wantSet || (err == nil) != step.wantSet {
			t.Errorf("after %s: set = %v, err = %v; want a set: %v", step.after, set != nil, err, step.wantSet)
		}
	}
}

// An issuer that has never been reached is not asked again until
// keySetRetryAfter has passed.
func TestKeySetCacheWaitsAfterAFailedFirstFetch(t *testing.T) {
	stub := &issuerStub{}
	stub.down.Store(true)
	cache := newKeySetCache(&http.Client{Transport: stub})
	ctx := context.Background()

	for _, after := range []time.Duration{0, 30 * time.Second} {
		if _, err := cache.keySet(ctx, stubURL, "k1", epoch.Add(after)); !errors.Is(err, ErrIssuerUnreachable) {
			t.Fatalf("after %s: err = %v, want ErrIssuerUnreachable", after, err)
		}
	}
	if got := stub.fetches.Load(); got != 1 {
		t.Errorf("fetches = %d, want 1", got)
	}
}

// Requests that need a key set at the same time share one fetch.
func TestKeySetCacheSharesAFetch(t *testing.T) {
	_, public := rsaKeys(t, "k1")
	synctest.Test(t, func(t *testing.T) {
		stub := &issuerStub{set: public, release: make(chan struct{})}
		cache := newKeySetCache(&http.Client{Transport: stub})

		var wg sync.WaitGroup
		errs := make(chan error, 5)
		for range 5 {
			wg.Go(func() {
				_, err := cache.keySet(context.Background(), stubURL, "k1", epoch)
				errs <- err
			})
		}
		synctest.Wait()
		close(stub.release)
		wg.Wait()
		close(errs)

		for err := range errs {
			if err != nil {
				t.Error(err)
			}
		}
		if got := stub.fetches.Load(); got != 1 {
			t.Errorf("fetches = %d, want 1", got)
		}
	})
}

// oversizedIssuer serves a key set larger than keySetMaxBodySize.
type oversizedIssuer struct{}

func (oversizedIssuer) RoundTrip(r *http.Request) (*http.Response, error) {
	body := `{"keys":[],"padding":"` + strings.Repeat("x", keySetMaxBodySize) + `"}`
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// A key set larger than keySetMaxBodySize is refused.
func TestKeySetCacheRefusesAnOversizedSet(t *testing.T) {
	cache := newKeySetCache(&http.Client{Transport: oversizedIssuer{}})
	if _, err := cache.keySet(context.Background(), stubURL, "k1", epoch); !errors.Is(err, ErrIssuerUnreachable) {
		t.Errorf("keySet = %v, want ErrIssuerUnreachable", err)
	}
}

// A key set nobody has used for keySetMaxStaleAge is dropped once another is
// stored.
func TestKeySetCacheDropsSetsNotUsedForADay(t *testing.T) {
	_, public := rsaKeys(t, "k1")
	cache := newKeySetCache(&http.Client{Transport: &issuerStub{set: public}})
	ctx := context.Background()
	if _, err := cache.keySet(ctx, "https://unused.example/jwks", "k1", epoch); err != nil {
		t.Fatal(err)
	}

	if _, err := cache.keySet(ctx, stubURL, "k1", epoch.Add(keySetMaxStaleAge-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.entries["https://unused.example/jwks"]; !ok {
		t.Fatal("a set was dropped before a day had passed")
	}
	if _, err := cache.keySet(ctx, "https://another.example/jwks", "k1", epoch.Add(keySetMaxStaleAge)); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.entries["https://unused.example/jwks"]; ok {
		t.Error("a set nobody used for a day is still kept")
	}
}

// The cache keeps keySetCacheSize sets at most, and drops the one stored
// longest ago to make room.
func TestKeySetCacheKeepsAtMostItsSize(t *testing.T) {
	_, public := rsaKeys(t, "k1")
	cache := newKeySetCache(&http.Client{Transport: &issuerStub{set: public}})
	ctx := context.Background()
	for i := range keySetCacheSize + 1 {
		if _, err := cache.keySet(ctx, fmt.Sprintf("https://idp%d.example/jwks", i), "k1", epoch.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if len(cache.entries) != keySetCacheSize {
		t.Errorf("the cache holds %d sets, want %d", len(cache.entries), keySetCacheSize)
	}
	if _, ok := cache.entries["https://idp0.example/jwks"]; ok {
		t.Error("the set stored longest ago is still kept")
	}
}
