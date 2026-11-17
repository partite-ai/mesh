package artifactcache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func digestOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// fetchOf returns a fetch of content, and a count of the times it was called.
func fetchOf(content string) (func(context.Context) (io.ReadCloser, error), *atomic.Int32) {
	var calls atomic.Int32
	return func(context.Context) (io.ReadCloser, error) {
		calls.Add(1)
		return io.NopCloser(strings.NewReader(content)), nil
	}, &calls
}

func readAll(t *testing.T, f *os.File) string {
	t.Helper()
	defer f.Close()
	content, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// An artifact is fetched the first time it is opened, and read from disk after.
func TestAnArtifactIsFetchedOnce(t *testing.T) {
	c, err := New(t.TempDir(), 100)
	if err != nil {
		t.Fatal(err)
	}
	fetch, calls := fetchOf("hello")
	for range 2 {
		f, err := c.Open(t.Context(), digestOf("hello"), fetch)
		if err != nil {
			t.Fatal(err)
		}
		if got := readAll(t, f); got != "hello" {
			t.Errorf("content = %q", got)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("fetched %d times, want 1", calls.Load())
	}
}

// Content that doesn't match its digest, or is larger than the cache, is
// refused and not kept, nor is its partial file.
func TestABadDownloadIsNotKept(t *testing.T) {
	dir := t.TempDir()
	c, err := New(dir, 5)
	if err != nil {
		t.Fatal(err)
	}
	wrong, _ := fetchOf("hellO")
	if _, err := c.Open(t.Context(), digestOf("hello"), wrong); err == nil {
		t.Error("content that doesn't match its digest was taken")
	}
	large, _ := fetchOf("hello!")
	if _, err := c.Open(t.Context(), digestOf("hello!"), large); err == nil {
		t.Error("content larger than the cache was taken")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("the cache folder holds %d files, want none", len(files))
	}
	if _, err := c.Open(t.Context(), "not-a-digest", wrong); err == nil {
		t.Error("a malformed digest was taken")
	}
}

// The artifacts used least recently are evicted to keep the cache under its
// size.
func TestTheLeastRecentlyUsedArtifactIsEvicted(t *testing.T) {
	dir := t.TempDir()
	c, err := New(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	open := func(content string) {
		t.Helper()
		fetch, _ := fetchOf(content)
		f, err := c.Open(t.Context(), digestOf(content), fetch)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	open("aaaa")
	open("bbbb")
	open("aaaa")
	open("cccc")
	for content, kept := range map[string]bool{"aaaa": true, "bbbb": false, "cccc": true} {
		if _, err := os.Stat(filepath.Join(dir, digestOf(content))); (err == nil) != kept {
			t.Errorf("%s: kept %v, want %v", content, err == nil, kept)
		}
	}
}

// A cache made on a folder keeps the artifacts in it, in the order they were
// last used, and deletes downloads that didn't finish.
func TestACacheKeepsTheArtifactsInItsFolder(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour)
	for i, content := range []string{"older", "newer"} {
		p := filepath.Join(dir, digestOf(content))
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		used := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, used, used); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, partialPrefix+"1"), []byte("part"), 0o600); err != nil {
		t.Fatal(err)
	}

	c, err := New(dir, 5)
	if err != nil {
		t.Fatal(err)
	}
	fetch, calls := fetchOf("newer")
	f, err := c.Open(t.Context(), digestOf("newer"), fetch)
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, f); got != "newer" || calls.Load() != 0 {
		t.Errorf("content = %q, fetched %d times; want the file in the folder", got, calls.Load())
	}
	for name, kept := range map[string]bool{digestOf("older"): false, digestOf("newer"): true, partialPrefix + "1": false} {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != kept {
			t.Errorf("%s: kept %v, want %v", name, err == nil, kept)
		}
	}
}

// Callers that open an artifact at once share one fetch. When the caller
// whose fetch it is gives up, the fetch is tried again for the others.
func TestCallersShareAFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, err := New(t.TempDir(), 100)
		if err != nil {
			t.Fatal(err)
		}
		release := make(chan struct{})
		var calls atomic.Int32
		fetch := func(ctx context.Context) (io.ReadCloser, error) {
			calls.Add(1)
			select {
			case <-release:
				return io.NopCloser(strings.NewReader("hello")), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}

		first, giveUp := context.WithCancel(t.Context())
		firstDone := make(chan error, 1)
		go func() {
			_, err := c.Open(first, digestOf("hello"), fetch)
			firstDone <- err
		}()
		synctest.Wait()

		var wg sync.WaitGroup
		results := make([]string, 3)
		for i := range results {
			wg.Go(func() {
				f, err := c.Open(t.Context(), digestOf("hello"), fetch)
				if err != nil {
					results[i] = err.Error()
					return
				}
				results[i] = readAll(t, f)
			})
		}
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatalf("%d fetches while the first runs, want 1", calls.Load())
		}

		giveUp()
		if err := <-firstDone; err == nil {
			t.Error("the caller that gave up got the artifact")
		}
		synctest.Wait()
		close(release)
		wg.Wait()
		for i, got := range results {
			if got != "hello" {
				t.Errorf("caller %d got %q", i, got)
			}
		}
		if calls.Load() != 2 {
			t.Errorf("%d fetches, want 2: the one given up, and one for the rest", calls.Load())
		}
	})
}
