package transfer_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/transfer"
)

const body = "the bytes that should come back down the link"

// notes is a content store of notes by name, whose payload is the name. A
// download opens the note, and a put stores it, or fails with putErr.
type notes struct {
	notes      map[string]string
	unseekable bool
	closed     bool
	// served is the content of the last seekable download.
	served io.Reader
	putErr error
}

type closeTracker struct {
	io.ReadSeeker
	closed *bool
}

func (c closeTracker) Close() error {
	*c.closed = true
	return nil
}

func (n *notes) OpenDownload(_ context.Context, payload json.RawMessage) (*transfer.Download, error) {
	var name string
	if err := json.Unmarshal(payload, &name); err != nil {
		return nil, err
	}
	note, ok := n.notes[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	content := closeTracker{strings.NewReader(note), &n.closed}
	var download *transfer.Download
	if n.unseekable {
		download = transfer.NewDownload(struct{ io.Reader }{content}, content)
	} else {
		n.served = content
		download = transfer.NewDownload(content, content)
	}
	download.Name = name
	download.Size = int64(len(note))
	return download, nil
}

func (n *notes) Put(_ context.Context, payload json.RawMessage, body io.Reader) error {
	var name string
	if err := json.Unmarshal(payload, &name); err != nil {
		return err
	}
	content, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if n.putErr != nil {
		return n.putErr
	}
	n.notes[name] = string(content)
	return nil
}

func newService(t *testing.T) (*transfer.Service, *notes, context.Context) {
	t.Helper()
	store := &notes{notes: map[string]string{"notes.txt": body}}
	service := transfer.NewService(transfer.NewMemGrantStore())
	service.Register("note", store)
	ctx := baseurl.WithBaseURL(t.Context(), &url.URL{Scheme: "https", Host: "mesh.example", Path: "/"})
	return service, store, ctx
}

func serve(service *transfer.Service, method, rawURL string, body io.Reader, header http.Header) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	service.Mount(mux)
	req := httptest.NewRequest(method, rawURL, body)
	for k, vs := range header {
		req.Header[k] = vs
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// noteURL is a URL that moves the note name in direction.
func noteURL(t *testing.T, service *transfer.Service, ctx context.Context, direction transfer.Direction, name string) string {
	t.Helper()
	link, _, err := service.GenerateURL(ctx, noteGrant(direction, name), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func noteGrant(direction transfer.Direction, name string) transfer.Grant {
	payload, _ := json.Marshal(name)
	return transfer.Grant{Store: "note", Direction: direction, Payload: payload}
}

// A bare GET carrying nothing but the token gets the content, served as an
// opaque attachment under the name the store gives it. The content is closed.
func TestADownloadServesTheContent(t *testing.T) {
	service, store, ctx := newService(t)
	rec := serve(service, http.MethodGet, noteURL(t, service, ctx, transfer.DirectionDownload, "notes.txt"), nil, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != body {
		t.Fatalf("status %d, body %q", rec.Code, rec.Body.String())
	}
	if !store.closed {
		t.Error("the handler leaked the content it was handed")
	}
	for header, want := range map[string]string{
		"Content-Disposition":    "attachment; filename=notes.txt",
		"Content-Type":           "application/octet-stream",
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "private, no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

// readFromRecorder records what the response is asked to read from, as a
// connection that sends files from the kernel does.
type readFromRecorder struct {
	*httptest.ResponseRecorder
	readFrom io.Reader
}

func (r *readFromRecorder) ReadFrom(src io.Reader) (int64, error) {
	r.readFrom = src
	return io.Copy(r.ResponseRecorder, src)
}

// The content a store gives is what the response reads from.
func TestADownloadIsServedFromTheContentItself(t *testing.T) {
	service, store, ctx := newService(t)
	mux := http.NewServeMux()
	service.Mount(mux)
	rec := &readFromRecorder{ResponseRecorder: httptest.NewRecorder()}
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, noteURL(t, service, ctx, transfer.DirectionDownload, "notes.txt"), nil))
	limited, ok := rec.readFrom.(*io.LimitedReader)
	if rec.Body.String() != body || !ok || limited.R != store.served {
		t.Errorf("the response read %T, not the content it was given", rec.readFrom)
	}
}

// Ranged requests work for content that can seek, which is how most download
// managers fetch a large file; content that can't seek is streamed whole.
func TestADownloadIsRangedWhenItCanSeek(t *testing.T) {
	service, store, ctx := newService(t)
	rec := serve(service, http.MethodGet, noteURL(t, service, ctx, transfer.DirectionDownload, "notes.txt"), nil, http.Header{"Range": {"bytes=4-8"}})
	if rec.Code != http.StatusPartialContent || rec.Body.String() != body[4:9] {
		t.Errorf("a ranged request: status %d, body %q", rec.Code, rec.Body.String())
	}

	store.unseekable = true
	rec = serve(service, http.MethodGet, noteURL(t, service, ctx, transfer.DirectionDownload, "notes.txt"), nil, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != body || rec.Header().Get("Content-Length") != fmt.Sprint(len(body)) {
		t.Errorf("unseekable content: status %d, length %q, body %q", rec.Code, rec.Header().Get("Content-Length"), rec.Body.String())
	}
}

// An unknown token, one for the other direction, or one whose content is
// gone, is not found, saying nothing about why. A URL isn't made for a
// content store not registered, or a grant of no direction.
func TestATokenThatDoesntServeIsNotFound(t *testing.T) {
	service, store, ctx := newService(t)
	download := noteURL(t, service, ctx, transfer.DirectionDownload, "notes.txt")
	upload := noteURL(t, service, ctx, transfer.DirectionUpload, "new.txt")
	unregistered := noteGrant(transfer.DirectionDownload, "notes.txt")
	unregistered.Store = "unregistered"
	if _, _, err := service.GenerateURL(ctx, unregistered, time.Minute); err == nil {
		t.Error("a URL was made for a content store not registered")
	}
	if _, _, err := service.GenerateURL(ctx, noteGrant("sideways", "notes.txt"), time.Minute); err == nil {
		t.Error("a URL was made for a grant of no direction")
	}
	gone := noteURL(t, service, ctx, transfer.DirectionDownload, "gone.txt")
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"an unknown token":     serve(service, http.MethodGet, "https://mesh.example/downloads/made-up", nil, nil),
		"an upload token":      serve(service, http.MethodGet, strings.Replace(upload, transfer.UploadMountPath, transfer.DownloadMountPath, 1), nil, nil),
		"a download token":     serve(service, http.MethodPut, strings.Replace(download, transfer.DownloadMountPath, transfer.UploadMountPath, 1), strings.NewReader("x"), nil),
		"content that is gone": serve(service, http.MethodGet, gone, nil, nil),
	} {
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", name, rec.Code)
		}
	}
	if _, ok := store.notes["x"]; ok {
		t.Error("a download token wrote content")
	}
}

// A URL can only be made for a request with a base URL.
func TestAURLNeedsABaseURL(t *testing.T) {
	service, _, _ := newService(t)
	if _, _, err := service.GenerateURL(t.Context(), noteGrant(transfer.DirectionDownload, "notes.txt"), time.Minute); err == nil {
		t.Error("a URL was made with no base URL")
	}
}

// cutOffBody sends some bytes, then ends early, as an HTTP/1 body does when
// its client stops sending.
type cutOffBody struct{ sent bool }

func (b *cutOffBody) Read(p []byte) (int, error) {
	if b.sent {
		return 0, io.ErrUnexpectedEOF
	}
	b.sent = true
	return copy(p, "part of it"), nil
}

// A PUT stores the body through the content store, and the store's errors
// become statuses. A body that ends early, or a request cancelled as an HTTP/2
// stream is when its client goes, is an upload not received in full.
func TestAnUploadIsPutThroughItsContentStore(t *testing.T) {
	for _, tc := range []struct {
		name   string
		putErr error
		body   io.Reader
		want   int
	}{
		{"stored", nil, strings.NewReader("hello"), http.StatusCreated},
		{"already there", fmt.Errorf("wrap: %w", transfer.ErrExists), strings.NewReader("hello"), http.StatusConflict},
		{"rejected", fmt.Errorf("wrap: %w", transfer.ErrRejected), strings.NewReader("hello"), http.StatusBadRequest},
		{"out of space", &fs.PathError{Op: "write", Path: "f", Err: syscall.EDQUOT}, strings.NewReader("hello"), http.StatusInsufficientStorage},
		{"cut off", nil, &cutOffBody{}, http.StatusBadRequest},
		{"failed", errors.New("disk on fire"), strings.NewReader("hello"), http.StatusInternalServerError},
	} {
		service, store, ctx := newService(t)
		store.putErr = tc.putErr
		upload := noteURL(t, service, ctx, transfer.DirectionUpload, "new.txt")
		if rec := serve(service, http.MethodPut, upload, tc.body, nil); rec.Code != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, rec.Code, tc.want)
		}
		if tc.want == http.StatusCreated && store.notes["new.txt"] != "hello" {
			t.Errorf("%s: stored %q", tc.name, store.notes["new.txt"])
		}
	}
}

// An upload whose request is cancelled, as an HTTP/2 stream is when its client
// goes, is not received in full, whatever error the store returns.
func TestACancelledUploadIsNotReceivedInFull(t *testing.T) {
	service, store, ctx := newService(t)
	store.putErr = errors.New("stream closed")
	upload := noteURL(t, service, ctx, transfer.DirectionUpload, "new.txt")
	mux := http.NewServeMux()
	service.Mount(mux)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(cancelled, http.MethodPut, upload, strings.NewReader("hello")))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status %d, want 400", rec.Code)
	}
}
