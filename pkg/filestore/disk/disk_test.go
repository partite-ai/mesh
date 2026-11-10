package disk

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/partite-ai/mesh/pkg/filestore"
)

func newBackend(t *testing.T) (*Backend, string) {
	t.Helper()
	root := t.TempDir()
	b, err := New(root)
	if err != nil {
		t.Fatalf("New(%q): %v", root, err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b, root
}

func TestOpenGlobalLayout(t *testing.T) {
	b, root := newBackend(t)
	_, err := b.Open(t.Context(), filestore.Description{Name: "uploads", Scope: filestore.ScopeGlobal})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	want := filepath.Join(root, "global", "uploads")
	info, err := os.Stat(want)
	if err != nil {
		t.Fatalf("expected directory at %q: %v", want, err)
	}
	if !info.IsDir() {
		t.Fatalf("expected %q to be a directory", want)
	}
}

func TestOpenConversationLayout(t *testing.T) {
	b, root := newBackend(t)
	_, err := b.Open(t.Context(), filestore.Description{
		Name:           "notes",
		Scope:          filestore.ScopeConversation,
		ConversationID: "conv-1",
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	want := filepath.Join(root, "conversations", "conv-1", "notes")
	info, err := os.Stat(want)
	if err != nil {
		t.Fatalf("expected directory at %q: %v", want, err)
	}
	if !info.IsDir() {
		t.Fatalf("expected %q to be a directory", want)
	}
}

func TestRemoveConversation(t *testing.T) {
	b, root := newBackend(t)
	for _, conv := range []string{"conv-1", "conv-2"} {
		for _, name := range []string{"notes", "uploads"} {
			if _, err := b.Open(t.Context(), filestore.Description{
				Name:           name,
				Scope:          filestore.ScopeConversation,
				ConversationID: conv,
			}); err != nil {
				t.Fatalf("Open: %v", err)
			}
		}
	}

	if err := b.RemoveConversation(t.Context(), "conv-1"); err != nil {
		t.Fatalf("RemoveConversation: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "conversations", "conv-1")); !os.IsNotExist(err) {
		t.Fatalf("conv-1 still present (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(root, "conversations", "conv-2", "notes")); err != nil {
		t.Fatalf("conv-2 was removed: %v", err)
	}

	if err := b.RemoveConversation(t.Context(), "conv-1"); err != nil {
		t.Fatalf("RemoveConversation of a missing conversation: %v", err)
	}
}

func TestOpenEscapesNameAndConversationID(t *testing.T) {
	b, root := newBackend(t)
	_, err := b.Open(t.Context(), filestore.Description{
		Name:           "weird/name",
		Scope:          filestore.ScopeConversation,
		ConversationID: "conv/with/slash",
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	want := filepath.Join(root, "conversations", "conv%2Fwith%2Fslash", "weird%2Fname")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("expected escaped directory at %q: %v", want, err)
	}
}

func TestOpenInvalidDescription(t *testing.T) {
	b, _ := newBackend(t)
	_, err := b.Open(t.Context(), filestore.Description{Scope: filestore.ScopeGlobal})
	if err == nil {
		t.Fatal("expected error for empty Name")
	}
}

func TestOpenReturnsDirectoryAsRootFile(t *testing.T) {
	b, _ := newBackend(t)
	fsys, err := b.Open(t.Context(), filestore.Description{Name: "uploads", Scope: filestore.ScopeGlobal})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	f, err := fsys.Open(".")
	if err != nil {
		t.Fatalf("Open(\".\"): %v", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if !info.IsDir() {
		t.Fatal("expected root file to be a directory")
	}
	if _, ok := f.(fs.ReadDirFile); !ok {
		t.Fatal("root file does not implement fs.ReadDirFile")
	}
}

// openRoot is a test helper: returns the storeDir for an Open(".") on
// the named global store.
func openRoot(t *testing.T, b *Backend, name string) *storeDir {
	t.Helper()
	fsys, err := b.Open(t.Context(), filestore.Description{Name: name, Scope: filestore.ScopeGlobal})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	root, err := fsys.Open(".")
	if err != nil {
		t.Fatalf("Open(\".\"): %v", err)
	}
	t.Cleanup(func() { _ = root.Close() })
	dir, ok := root.(*storeDir)
	if !ok {
		t.Fatalf("root file is %T, want *storeDir", root)
	}
	return dir
}

func TestStoreDir_OpenAt_WriteThenRead(t *testing.T) {
	b, _ := newBackend(t)
	dir := openRoot(t, b, "uploads")

	w, err := dir.OpenAt("hello.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenAt write: %v", err)
	}
	if _, err := io.WriteString(w.(io.Writer), "hi"); err != nil {
		t.Fatalf("WriteString: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close write: %v", err)
	}

	r, err := dir.OpenAt("hello.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenAt read: %v", err)
	}
	defer r.Close()
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(got) != "hi" {
		t.Fatalf("got %q, want %q", string(got), "hi")
	}
}

func TestStoreDir_MkdirAt_ThenReadDir(t *testing.T) {
	b, _ := newBackend(t)
	dir := openRoot(t, b, "uploads")

	if err := dir.MkdirAt("sub", 0o755); err != nil {
		t.Fatalf("MkdirAt: %v", err)
	}
	entries, err := dir.ReadDir(-1)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.Name() == "sub" && e.IsDir() {
			found = true
		}
	}
	if !found {
		t.Fatalf("did not find sub/ in entries: %v", entries)
	}
}

func TestStoreDir_UnlinkAt(t *testing.T) {
	b, _ := newBackend(t)
	dir := openRoot(t, b, "uploads")

	w, err := dir.OpenAt("doomed.txt", os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatalf("OpenAt: %v", err)
	}
	_ = w.Close()
	if err := dir.UnlinkAt("doomed.txt"); err != nil {
		t.Fatalf("UnlinkAt: %v", err)
	}
	if _, err := dir.StatAt("doomed.txt"); err == nil {
		t.Fatal("expected StatAt to fail after UnlinkAt")
	}
}

func TestStoreDir_RmdirAt(t *testing.T) {
	b, _ := newBackend(t)
	dir := openRoot(t, b, "uploads")

	if err := dir.MkdirAt("empty", 0o755); err != nil {
		t.Fatalf("MkdirAt: %v", err)
	}
	if err := dir.RmdirAt("empty"); err != nil {
		t.Fatalf("RmdirAt: %v", err)
	}
	if _, err := dir.StatAt("empty"); err == nil {
		t.Fatal("expected StatAt to fail after RmdirAt")
	}
}

func TestStoreDir_StatAt(t *testing.T) {
	b, _ := newBackend(t)
	dir := openRoot(t, b, "uploads")

	w, err := dir.OpenAt("a.txt", os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatalf("OpenAt: %v", err)
	}
	_, _ = w.(io.Writer).Write([]byte("xyz"))
	_ = w.Close()

	info, err := dir.StatAt("a.txt")
	if err != nil {
		t.Fatalf("StatAt: %v", err)
	}
	if info.Size() != 3 {
		t.Fatalf("Size = %d, want 3", info.Size())
	}
}

func TestStoreDir_PathTraversalRejected(t *testing.T) {
	b, _ := newBackend(t)
	dir := openRoot(t, b, "uploads")

	_, err := dir.OpenAt("../escape.txt", os.O_WRONLY|os.O_CREATE, 0o644)
	if err == nil {
		t.Fatal("expected OpenAt to reject '..' traversal")
	}
}

func TestStoreDir_SymlinkEscapeRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics differ on Windows")
	}
	b, root := newBackend(t)

	outside := filepath.Join(root, "..", "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(outside) })
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("nope"), 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	storeDirPath := filepath.Join(root, "global", "uploads")
	if err := os.MkdirAll(storeDirPath, 0o755); err != nil {
		t.Fatalf("mkdir storeDir: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(storeDirPath, "out")); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	dir := openRoot(t, b, "uploads")
	if _, err := dir.OpenAt("out/secret", os.O_RDONLY, 0); err == nil {
		t.Fatal("expected OpenAt through escaping symlink to fail")
	}
}

// openFDs is the number of file descriptors the process has open.
func openFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skipf("cannot count open file descriptors: %v", err)
	}
	return len(entries)
}

// A closed store, and the files and folders opened from it and closed, hold no
// file descriptors.
func TestAClosedStoreHoldsNoDescriptors(t *testing.T) {
	b, _ := newBackend(t)
	desc := filestore.Description{Name: "uploads", Scope: filestore.ScopeGlobal}
	use := func() {
		fsys, err := b.Open(t.Context(), desc)
		if err != nil {
			t.Fatal(err)
		}
		dir, err := fsys.Open(".")
		if err != nil {
			t.Fatal(err)
		}
		dir.Close()
		if err := fsys.Close(); err != nil {
			t.Fatal(err)
		}
	}
	use()
	before := openFDs(t)
	for range 100 {
		use()
	}
	if after := openFDs(t); after > before {
		t.Errorf("%d file descriptors open after 100 uses, %d before", after, before)
	}
}
