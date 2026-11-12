package filetransfer_test

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/partite-ai/mesh/pkg/filestore/filetransfer"
)

const body = "the bytes that should come back down the link"

// fixedGrants hands out one file for one token, standing in for whatever
// a caller resolves tokens against.
type fixedGrants struct {
	token  string
	fsys   fs.FS
	name   string
	closed *bool
}

func (g fixedGrants) RedeemDownload(_ context.Context, token string) (fs.File, bool) {
	if token != g.token {
		return nil, false
	}
	f, err := g.fsys.Open(g.name)
	if err != nil {
		return nil, false
	}
	if g.closed != nil {
		return &trackedFile{File: f, closed: g.closed}, true
	}
	return f, true
}

type trackedFile struct {
	fs.File
	closed *bool
}

func (f *trackedFile) Close() error {
	*f.closed = true
	return f.File.Close()
}

func serve(t *testing.T, grants filetransfer.DownloadGrantStore, rawURL string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()

	mux := http.NewServeMux()
	mux.Handle(filetransfer.NewDownloadHandler(grants))

	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for k, vs := range header {
		req.Header[k] = vs
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func newGrants(closed *bool) fixedGrants {
	return fixedGrants{
		token:  "sometoken",
		fsys:   fstest.MapFS{"notes.txt": &fstest.MapFile{Data: []byte(body)}},
		name:   "notes.txt",
		closed: closed,
	}
}

func tokenURL(t *testing.T, token string) string {
	t.Helper()
	return filetransfer.DownloadURL(&url.URL{Scheme: "https", Host: "mesh.example", Path: "/"}, token)
}

// TestServesTheFile is the whole contract: a bare GET carrying nothing
// but the token gets the bytes.
func TestServesTheFile(t *testing.T) {
	var closed bool
	rec := serve(t, newGrants(&closed), tokenURL(t, "sometoken"), nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != body {
		t.Fatalf("body = %q, want %q", rec.Body.String(), body)
	}
	if !closed {
		t.Fatal("the handler leaked the file it was handed")
	}
}

// TestFileNamesItself checks the handler takes the download name from
// the file rather than needing the grant to carry one.
func TestFileNamesItself(t *testing.T) {
	rec := serve(t, newGrants(nil), tokenURL(t, "sometoken"), nil)

	if got := rec.Header().Get("Content-Disposition"); got != "attachment; filename=notes.txt" {
		t.Fatalf("Content-Disposition = %q", got)
	}
}

// TestServedAsOpaqueAttachment checks a file can't be sniffed into
// something a browser will execute against this origin.
func TestServedAsOpaqueAttachment(t *testing.T) {
	rec := serve(t, newGrants(nil), tokenURL(t, "sometoken"), nil)

	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("Content-Type = %q, want application/octet-stream", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

// TestRangeRequest covers resumed and chunked transfers, which is how
// most download managers fetch a large file.
func TestRangeRequest(t *testing.T) {
	rec := serve(t, newGrants(nil), tokenURL(t, "sometoken"), http.Header{"Range": {"bytes=4-8"}})

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", rec.Code)
	}
	if got, want := rec.Body.String(), body[4:9]; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

// TestUnredeemableTokenIsNotFound checks the handler says nothing about
// why a token didn't work.
func TestUnredeemableTokenIsNotFound(t *testing.T) {
	rec := serve(t, newGrants(nil), tokenURL(t, "someothertoken"), nil)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestUnseekableFileStillStreams checks a filestore whose files can't
// seek still serves, just without range support.
func TestUnseekableFileStillStreams(t *testing.T) {
	grants := unseekableGrants{inner: newGrants(nil)}
	rec := serve(t, grants, tokenURL(t, "sometoken"), nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != body {
		t.Fatalf("body = %q, want %q", rec.Body.String(), body)
	}
	if got := rec.Header().Get("Content-Length"); got != "45" {
		t.Fatalf("Content-Length = %q, want 45", got)
	}
}

type unseekableGrants struct{ inner fixedGrants }

func (g unseekableGrants) RedeemDownload(ctx context.Context, token string) (fs.File, bool) {
	f, ok := g.inner.RedeemDownload(ctx, token)
	if !ok {
		return nil, false
	}
	return readOnlyFile{f}, true
}

// readOnlyFile hides the Seek method fstest.MapFS files expose.
type readOnlyFile struct{ inner fs.File }

func (f readOnlyFile) Stat() (fs.FileInfo, error) { return f.inner.Stat() }
func (f readOnlyFile) Read(p []byte) (int, error) { return f.inner.Read(p) }
func (f readOnlyFile) Close() error               { return f.inner.Close() }

var _ io.Reader = readOnlyFile{}
