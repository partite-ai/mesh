package file

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/asset"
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
		if _, err := s.OpenBlob(ctx, key); !errors.Is(err, asset.ErrNotFound) {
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
		if _, err := s.OpenBlob(ctx, "abc123"); !errors.Is(err, asset.ErrNotFound) {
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
