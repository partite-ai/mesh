package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// configServer is a fake configuration server for a ConfigCache. It answers
// with body, or fails with err.
type configServer struct {
	mu      sync.Mutex
	body    string
	err     error
	fetches int
}

func (s *configServer) answer(body string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body, s.err = body, err
}

func (s *configServer) fetch(context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fetches++
	if s.err != nil {
		return nil, s.err
	}
	return []byte(s.body), nil
}

func (s *configServer) fetchCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fetches
}

var errUnreachable = errors.New("connection refused")

func newConfigCache(t *testing.T, staleWhileRevalidate bool, dir string) *ConfigCache {
	t.Helper()
	cache, err := NewConfigCache(30*time.Second, staleWhileRevalidate, dir)
	if err != nil {
		t.Fatal(err)
	}
	return cache
}

func wantResponse(t *testing.T, cache *ConfigCache, server *configServer, want string) {
	t.Helper()
	got, err := cache.response(t.Context(), "key", server.fetch)
	if err != nil {
		t.Fatalf("response: %v", err)
	}
	if string(got) != want {
		t.Fatalf("response = %s, want %s", got, want)
	}
}

// A response is used for the TTL. After that it is still used while it is
// fetched again in the background.
func TestAStaleResponseIsUsedWhileItIsFetchedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := newConfigCache(t, true, "")
		server := &configServer{body: "1"}

		wantResponse(t, cache, server, "1")
		server.answer("2", nil)
		wantResponse(t, cache, server, "1")
		if server.fetchCount() != 1 {
			t.Fatalf("fetches = %d within the TTL, want 1", server.fetchCount())
		}

		time.Sleep(31 * time.Second)
		wantResponse(t, cache, server, "1")
		synctest.Wait()
		wantResponse(t, cache, server, "2")
		if server.fetchCount() != 2 {
			t.Fatalf("fetches = %d, want 2", server.fetchCount())
		}
	})
}

// Without stale while revalidate, a response older than the TTL is fetched
// again before it is used.
func TestWithoutStaleWhileRevalidateAStaleResponseIsFetchedFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := newConfigCache(t, false, "")
		server := &configServer{body: "1"}

		wantResponse(t, cache, server, "1")
		server.answer("2", nil)
		time.Sleep(31 * time.Second)
		wantResponse(t, cache, server, "2")
	})
}

// While the server can't be reached, the last response is used, and the
// server is asked again only once per TTL.
func TestTheLastResponseIsUsedWhileTheServerIsUnreachable(t *testing.T) {
	for _, staleWhileRevalidate := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			cache := newConfigCache(t, staleWhileRevalidate, "")
			server := &configServer{body: "1"}
			wantResponse(t, cache, server, "1")

			for _, err := range []error{errUnreachable, &statusError{code: http.StatusBadGateway}, &statusError{code: http.StatusTooManyRequests}} {
				server.answer("", err)
				time.Sleep(31 * time.Second)
				wantResponse(t, cache, server, "1")
				synctest.Wait()
				wantResponse(t, cache, server, "1")
			}
			if server.fetchCount() != 4 {
				t.Errorf("fetches = %d, want one each TTL", server.fetchCount())
			}
		})
	}
}

// A response the server now refuses, such as one for a mesh it no longer
// has, is dropped.
func TestARefusedResponseIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		cache := newConfigCache(t, true, dir)
		server := &configServer{body: "1"}
		wantResponse(t, cache, server, "1")

		server.answer("", &statusError{code: http.StatusNotFound})
		time.Sleep(31 * time.Second)
		wantResponse(t, cache, server, "1")
		synctest.Wait()
		_, err := cache.response(t.Context(), "key", server.fetch)
		var status *statusError
		if !errors.As(err, &status) || status.code != http.StatusNotFound {
			t.Fatalf("err = %v, want the 404", err)
		}

		server.answer("", errUnreachable)
		if _, err := newConfigCache(t, true, dir).response(t.Context(), "key", server.fetch); !errors.Is(err, errUnreachable) {
			t.Fatalf("err = %v, want none kept on disk", err)
		}
	})
}

// A mesh that restarts while the server can't be reached uses what the last
// one kept on disk. While the server answers, its answer is used.
func TestAResponseKeptOnDiskIsUsedOnlyWhenTheServerIsUnreachable(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		server := &configServer{body: "1"}
		wantResponse(t, newConfigCache(t, true, dir), server, "1")

		server.answer("2", nil)
		wantResponse(t, newConfigCache(t, true, dir), server, "2")

		server.answer("", errUnreachable)
		wantResponse(t, newConfigCache(t, true, dir), server, "2")
	})
}

// Requests for a response no one has fetched yet wait for one fetch.
func TestRequestsForAResponseShareOneFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := newConfigCache(t, true, "")
		release := make(chan struct{})
		fetches := 0
		fetch := func(context.Context) ([]byte, error) {
			fetches++
			<-release
			return []byte("1"), nil
		}

		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				if got, err := cache.response(t.Context(), "key", fetch); err != nil || string(got) != "1" {
					t.Errorf("response = %s, %v", got, err)
				}
			})
		}
		synctest.Wait()
		close(release)
		wg.Wait()
		if fetches != 1 {
			t.Errorf("fetches = %d, want 1", fetches)
		}
	})
}

// A client with a cache keeps responses apart by API token, so a mesh given a
// token of another organization never uses what was kept for the first.
func TestCachedResponsesAreKeptApartByToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"token": r.Header.Get("Authorization")})
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	cache := newConfigCache(t, true, t.TempDir())

	for _, token := range []string{"first", "second"} {
		client := &remoteStoreClient{baseURL: serverURL, apiToken: token, cache: cache}
		var got map[string]string
		if err := client.Get(t.Context(), requestInfo{Path: "/meshversion", Target: &got}); err != nil {
			t.Fatal(err)
		}
		if got["token"] != "Bearer "+token {
			t.Errorf("response for %s = %v", token, got)
		}
	}
}
