package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestDiskBlobCache_RoundTrip(t *testing.T) {
	ctx := context.Background()
	cache, err := NewDiskBlobCache(t.TempDir())
	if err != nil {
		t.Fatalf("NewDiskBlobCache: %v", err)
	}

	data := []byte("hello particle world")
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])

	// Miss before write.
	if _, ok, err := cache.Get(ctx, key); err != nil {
		t.Fatalf("Get (miss): %v", err)
	} else if ok {
		t.Fatal("Get before Put should miss")
	}

	if err := cache.Put(ctx, key, data); err != nil {
		t.Fatalf("Put: %v", err)
	}

	got, ok, err := cache.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get (hit): %v", err)
	}
	if !ok {
		t.Fatal("Get after Put should hit")
	}
	if string(got) != string(data) {
		t.Errorf("Get returned %q, want %q", got, data)
	}
}

func TestDiskBlobCache_PutRejectsHashMismatch(t *testing.T) {
	ctx := context.Background()
	cache, err := NewDiskBlobCache(t.TempDir())
	if err != nil {
		t.Fatalf("NewDiskBlobCache: %v", err)
	}

	data := []byte("real content")
	wrongKey := strings.Repeat("a", 64) // valid hex shape, wrong hash

	err = cache.Put(ctx, wrongKey, data)
	if err == nil {
		t.Fatal("Put with mismatched hash should error")
	}
	if !strings.Contains(err.Error(), "hash mismatch") {
		t.Errorf("error %q does not mention hash mismatch", err)
	}
}

func TestDiskBlobCache_GetSelfHealsCorruption(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cache, err := NewDiskBlobCache(dir)
	if err != nil {
		t.Fatalf("NewDiskBlobCache: %v", err)
	}

	data := []byte("original")
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])
	if err := cache.Put(ctx, key, data); err != nil {
		t.Fatalf("Put: %v", err)
	}

	// Corrupt the on-disk content (filename still claims `key`).
	if err := os.WriteFile(filepath.Join(dir, key), []byte("tampered"), 0o600); err != nil {
		t.Fatalf("corrupt: %v", err)
	}

	got, ok, err := cache.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if ok {
		t.Fatalf("corrupted entry should miss, got %q", got)
	}
	// Corrupt entry must be cleaned up so a re-Put isn't blocked.
	if _, err := os.Stat(filepath.Join(dir, key)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("corrupted entry not deleted: stat err = %v", err)
	}
}

func TestDiskBlobCache_ValidateHash(t *testing.T) {
	ctx := context.Background()
	cache, err := NewDiskBlobCache(t.TempDir())
	if err != nil {
		t.Fatalf("NewDiskBlobCache: %v", err)
	}

	for _, bad := range []string{
		"",
		"short",
		strings.Repeat("g", 64),     // hex digits only
		strings.Repeat("A", 64),     // lowercase only
		strings.Repeat("a", 63),     // wrong length
		strings.Repeat("a", 65),     // wrong length
		"/etc/passwd" + strings.Repeat("a", 53),
	} {
		t.Run(bad, func(t *testing.T) {
			if _, _, err := cache.Get(ctx, bad); err == nil {
				t.Error("Get accepted invalid hash")
			}
			if err := cache.Put(ctx, bad, []byte("x")); err == nil {
				t.Error("Put accepted invalid hash")
			}
		})
	}
}

func TestDiskBlobCache_ConcurrentPut(t *testing.T) {
	// Two goroutines racing to Put the same blob must both succeed; final
	// state is a single valid entry.
	ctx := context.Background()
	cache, err := NewDiskBlobCache(t.TempDir())
	if err != nil {
		t.Fatalf("NewDiskBlobCache: %v", err)
	}

	data := []byte("racing payload")
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])

	var wg sync.WaitGroup
	errs := make([]error, 16)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = cache.Put(ctx, key, data)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("concurrent Put %d: %v", i, err)
		}
	}

	got, ok, err := cache.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("Get after concurrent Put: ok=%v err=%v", ok, err)
	}
	if string(got) != string(data) {
		t.Errorf("Get = %q, want %q", got, data)
	}
}
