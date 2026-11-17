package file

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/blob"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// A blob reads back as it was put, and once deleted opens as not found.
// Deleting blobs deletes each key's, skipping a key with none, and returns a
// key it can't delete.
func TestABlobIsKeptUntilDeleted(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	for _, key := range []string{"abc123", "def456"} {
		if err := s.PutBlob(ctx, key, strings.NewReader("hello"), 5); err != nil {
			t.Fatal(err)
		}
	}
	rc, err := s.OpenBlob(ctx, "abc123")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || string(got) != "hello" {
		t.Fatalf("read %q, %v; want hello", got, err)
	}

	failed, err := s.DeleteBlobs(ctx, []string{"abc123", "../x", "def456", "ghi789"})
	if err == nil || !slices.Equal(failed, []string{"../x"}) {
		t.Errorf("deleting returned %v, %v; want ../x, which can't be a key, and an error", failed, err)
	}
	for _, key := range []string{"abc123", "def456"} {
		if _, err := s.OpenBlob(ctx, key); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("deleted blob %s opens with %v, want ErrNotFound", key, err)
		}
	}
}

// A body longer or shorter than its size is refused, and leaves nothing
// under its key.
func TestABodyOfTheWrongSizeIsRefused(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	for _, size := range []int64{4, 6} {
		if err := s.PutBlob(ctx, "abc123", bytes.NewReader([]byte("hello")), size); err == nil {
			t.Errorf("five bytes put as %d were accepted", size)
		}
		if _, err := s.OpenBlob(ctx, "abc123"); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("after a refused put of size %d, the blob opens with %v, want ErrNotFound", size, err)
		}
	}
}

// A key is letters and digits, so it can't name a file outside the folder.
func TestAKeyIsLettersAndDigits(t *testing.T) {
	s := newStore(t)
	for _, key := range []string{"", "ab", "../abc", "ab/cd", "ab.cd"} {
		if err := s.PutBlob(t.Context(), key, strings.NewReader("x"), 1); err == nil {
			t.Errorf("key %q was accepted", key)
		}
	}
}

// A pending blob is kept apart from blobs, and a claim makes a blob of it
// under another key, with its size and SHA-256, keeping the pending blob until
// it is deleted. A claim of more than its limit stores nothing. A pending blob
// whose bytes don't match the digest given is refused.
func TestAPendingBlobIsClaimedIntoABlob(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	digest := sha256.Sum256([]byte("hello"))
	want := hex.EncodeToString(digest[:])
	pendingSize := func(key string) (int64, error) {
		t.Helper()
		rc, size, err := s.OpenPendingBlob(ctx, key)
		if err == nil {
			rc.Close()
		}
		return size, err
	}

	if err := s.PutPendingBlob(ctx, "up1", strings.NewReader("hello"), 5, optional.Of(want)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenBlob(ctx, "up1"); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a pending blob opened as a blob: %v", err)
	}
	if size, err := pendingSize("up1"); err != nil || size != 5 {
		t.Errorf("the pending blob = %d bytes, %v; want 5", size, err)
	}
	if _, _, err := s.ClaimPendingBlob(ctx, "up1", "abc999", 4); !errors.Is(err, blob.ErrTooLarge) {
		t.Errorf("a claim over its limit = %v, want ErrTooLarge", err)
	}
	if _, err := s.OpenBlob(ctx, "abc999"); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a claim over its limit stored a blob: %v", err)
	}
	size, got, err := s.ClaimPendingBlob(ctx, "up1", "abc123", 5)
	if err != nil || size != 5 || got != want {
		t.Errorf("claim = %d, %q, %v; want 5, %q", size, got, err, want)
	}
	rc, err := s.OpenBlob(ctx, "abc123")
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(rc)
	rc.Close()
	if string(content) != "hello" {
		t.Errorf("the blob holds %q, want hello", content)
	}
	if _, err := pendingSize("up1"); err != nil {
		t.Errorf("the pending blob is gone after the claim: %v", err)
	}
	if err := s.DeletePendingBlob(ctx, "up1"); err != nil {
		t.Fatal(err)
	}
	if _, err := pendingSize("up1"); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a deleted pending blob opens with %v, want ErrNotFound", err)
	}
	if _, _, err := s.ClaimPendingBlob(ctx, "up1", "def456", 5); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("claiming a deleted pending blob = %v, want ErrNotFound", err)
	}

	if err := s.PutPendingBlob(ctx, "up2", strings.NewReader("hellO"), 5, optional.Of(want)); err == nil {
		t.Error("a pending blob that doesn't match its digest was put")
	}
	if _, err := pendingSize("up2"); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("the refused pending blob opens with %v, want ErrNotFound", err)
	}
}

// The sweep deletes pending blobs put before the time it is given, and keeps
// later ones and blobs.
func TestOldPendingBlobsAreSwept(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	for _, key := range []string{"old1", "new1"} {
		if err := s.PutPendingBlob(ctx, key, strings.NewReader("x"), 1, optional.Uninitialized[string]()); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PutBlob(ctx, "abc123", strings.NewReader("x"), 1); err != nil {
		t.Fatal(err)
	}
	dayAgo := time.Now().Add(-25 * time.Hour)
	if err := s.root.Chtimes("pending/old1", dayAgo, dayAgo); err != nil {
		t.Fatal(err)
	}

	if err := s.DeletePendingBlobsPutBefore(ctx, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.OpenPendingBlob(ctx, "old1"); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("the old pending blob opens with %v, want ErrNotFound", err)
	}
	if rc, _, err := s.OpenPendingBlob(ctx, "new1"); err != nil {
		t.Errorf("the new pending blob was swept: %v", err)
	} else {
		rc.Close()
	}
	if _, err := s.OpenBlob(ctx, "abc123"); err != nil {
		t.Errorf("the blob was swept: %v", err)
	}
}

// A blob opens as a RangeReader.
func TestABlobOpensAsARangeReader(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if err := s.PutBlob(ctx, "abc123", strings.NewReader("0123456789"), 10); err != nil {
		t.Fatal(err)
	}
	rc, err := s.OpenBlob(ctx, "abc123")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	reader, ok := rc.(blob.RangeReader)
	if !ok {
		t.Fatalf("a blob opens as a %T, want a RangeReader", rc)
	}
	got := make([]byte, 4)
	if _, err := reader.ReadAt(got, 3); err != nil || string(got) != "3456" {
		t.Errorf("read %q, %v; want 3456", got, err)
	}
}
