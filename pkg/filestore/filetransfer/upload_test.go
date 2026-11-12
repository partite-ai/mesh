package filetransfer_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/partite-ai/mesh/pkg/filestore/filetransfer"
)

// folder is a folder whose files take at most room bytes, standing in for a
// store with a quota.
type folder struct {
	fs.File
	room    int
	files   map[string]*strings.Builder
	removed []string
}

func (d *folder) OpenAt(name string, flag int, _ fs.FileMode) (fs.File, error) {
	if _, ok := d.files[name]; ok && flag&os.O_EXCL != 0 {
		return nil, fs.ErrExist
	}
	d.files[name] = &strings.Builder{}
	return &file{folder: d, contents: d.files[name]}, nil
}

func (d *folder) UnlinkAt(name string) error {
	delete(d.files, name)
	d.removed = append(d.removed, name)
	return nil
}

func (d *folder) Close() error { return nil }

type file struct {
	fs.File
	folder   *folder
	contents *strings.Builder
}

func (f *file) Write(p []byte) (int, error) {
	if f.contents.Len()+len(p) > f.folder.room {
		return 0, &fs.PathError{Op: "write", Path: "f", Err: syscall.EDQUOT}
	}
	return f.contents.Write(p)
}

func (f *file) Close() error { return nil }

type uploadGrants struct{ dir *folder }

func (g uploadGrants) RedeemUpload(_ context.Context, token string) (fs.File, string, bool) {
	if token != "token" {
		return nil, "", false
	}
	return g.dir, "notes.txt", true
}

func put(t *testing.T, dir *folder, token string, body io.Reader) int {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(filetransfer.NewUploadHandler(uploadGrants{dir: dir}))
	req := httptest.NewRequest(http.MethodPut, filetransfer.UploadMountPath+"/"+token, body)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code
}

func newFolder(room int) *folder {
	return &folder{room: room, files: map[string]*strings.Builder{}}
}

func TestUploadWritesTheFile(t *testing.T) {
	dir := newFolder(100)
	if code := put(t, dir, "token", strings.NewReader("hello")); code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", code)
	}
	if got := dir.files["notes.txt"].String(); got != "hello" {
		t.Errorf("wrote %q, want hello", got)
	}
}

func TestUnknownUploadTokenIsNotFound(t *testing.T) {
	if code := put(t, newFolder(100), "other", strings.NewReader("hello")); code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", code)
	}
}

// A file the store has no room for fails with 507 and leaves nothing.
func TestUploadPastTheQuotaLeavesNoFile(t *testing.T) {
	dir := newFolder(3 << 20)
	if code := put(t, dir, "token", strings.NewReader(strings.Repeat("x", 4<<20))); code != http.StatusInsufficientStorage {
		t.Errorf("status = %d, want 507", code)
	}
	if _, ok := dir.files["notes.txt"]; ok || len(dir.removed) != 1 {
		t.Errorf("the partly written file is still there (removed %v)", dir.removed)
	}
}

// failingBody sends some bytes, then fails as a dropped connection does.
type failingBody struct{ sent bool }

func (b *failingBody) Read(p []byte) (int, error) {
	if b.sent {
		return 0, errors.New("connection reset")
	}
	b.sent = true
	return copy(p, "part of it"), nil
}

// An upload the client stops sending leaves nothing.
func TestUploadCutOffLeavesNoFile(t *testing.T) {
	dir := newFolder(100)
	if code := put(t, dir, "token", &failingBody{}); code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", code)
	}
	if _, ok := dir.files["notes.txt"]; ok {
		t.Error("the partly written file is still there")
	}
}
