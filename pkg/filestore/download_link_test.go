package filestore_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/partite-ai/mesh/pkg/filestore"
)

var (
	backendLink  = filestore.DownloadLink{URL: "https://cdn.example/signed", ExpiresAt: time.Unix(100, 0)}
	fallbackLink = filestore.DownloadLink{URL: "https://mesh.example/fallback", ExpiresAt: time.Unix(200, 0)}
)

// plainFile is a file whose backend has no idea how to mint a link —
// the disk filestore's case, and the reason the fallback exists.
func plainFile(t *testing.T) fs.File {
	t.Helper()
	f, err := fstest.MapFS{"notes.txt": &fstest.MapFile{}}.Open("notes.txt")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return f
}

type linkingFile struct {
	fs.File
	link filestore.DownloadLink
	err  error
}

func (f linkingFile) DownloadLink(context.Context, filestore.DownloadLinkOptions) (filestore.DownloadLink, error) {
	return f.link, f.err
}

// recordingIssuer stands in for the caller's own way of making a link.
type recordingIssuer struct {
	calls int
	opts  filestore.DownloadLinkOptions
	err   error
}

func (i *recordingIssuer) IssueDownloadLink(_ context.Context, opts filestore.DownloadLinkOptions) (filestore.DownloadLink, error) {
	i.calls++
	i.opts = opts
	if i.err != nil {
		return filestore.DownloadLink{}, i.err
	}
	return fallbackLink, nil
}

// TestPlainFileStillGetsALink is the point of the helper: a file from a
// filestore that can't link anything still comes back with a usable URL.
func TestPlainFileStillGetsALink(t *testing.T) {
	issuer := &recordingIssuer{}
	opts := filestore.DownloadLinkOptions{TTL: 90 * time.Second, FileName: "notes.txt"}

	link, err := filestore.DownloadLinkFor(t.Context(), plainFile(t), opts, issuer)
	if err != nil {
		t.Fatalf("DownloadLinkFor: %v", err)
	}
	if link != fallbackLink {
		t.Fatalf("link = %+v, want the fallback's %+v", link, fallbackLink)
	}
	if issuer.calls != 1 {
		t.Fatalf("fallback called %d times, want 1", issuer.calls)
	}
	// The fallback has to see the same terms the backend would have, or
	// the two paths produce links with different lifetimes.
	if issuer.opts != opts {
		t.Fatalf("fallback got opts %+v, want %+v", issuer.opts, opts)
	}
}

// TestBackendLinkWins checks the optimal path is preferred and the
// fallback is left untouched, so the bytes skip this process entirely.
func TestBackendLinkWins(t *testing.T) {
	issuer := &recordingIssuer{}
	f := linkingFile{File: plainFile(t), link: backendLink}

	link, err := filestore.DownloadLinkFor(t.Context(), f, filestore.DownloadLinkOptions{}, issuer)
	if err != nil {
		t.Fatalf("DownloadLinkFor: %v", err)
	}
	if link != backendLink {
		t.Fatalf("link = %+v, want the backend's %+v", link, backendLink)
	}
	if issuer.calls != 0 {
		t.Fatalf("fallback called %d times, want 0", issuer.calls)
	}
}

// TestDeclinedBackendFallsBack covers a backend that could link in
// principle but isn't configured to — it must not cost the caller a
// link.
func TestDeclinedBackendFallsBack(t *testing.T) {
	issuer := &recordingIssuer{}
	f := linkingFile{File: plainFile(t), err: filestore.ErrDownloadLinkUnavailable}

	link, err := filestore.DownloadLinkFor(t.Context(), f, filestore.DownloadLinkOptions{}, issuer)
	if err != nil {
		t.Fatalf("DownloadLinkFor: %v", err)
	}
	if link != fallbackLink {
		t.Fatalf("link = %+v, want the fallback's %+v", link, fallbackLink)
	}
	if issuer.calls != 1 {
		t.Fatalf("fallback called %d times, want 1", issuer.calls)
	}
}

// TestBackendFailurePropagates draws the line the other way: a backend
// that broke is a real fault, not a capability gap, so it surfaces
// instead of silently rerouting the transfer through this process.
func TestBackendFailurePropagates(t *testing.T) {
	boom := errors.New("signing credentials expired")
	issuer := &recordingIssuer{}
	f := linkingFile{File: plainFile(t), err: boom}

	_, err := filestore.DownloadLinkFor(t.Context(), f, filestore.DownloadLinkOptions{}, issuer)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if issuer.calls != 0 {
		t.Fatalf("fallback called %d times, want 0", issuer.calls)
	}
}

func TestFallbackErrorPropagates(t *testing.T) {
	boom := errors.New("grant store unreachable")
	issuer := &recordingIssuer{err: boom}

	_, err := filestore.DownloadLinkFor(t.Context(), plainFile(t), filestore.DownloadLinkOptions{}, issuer)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}

// TestNoFallbackLeavesNothingToTry documents the one case the helper
// can't satisfy: no fallback supplied and a file that can't link itself.
func TestNoFallbackLeavesNothingToTry(t *testing.T) {
	_, err := filestore.DownloadLinkFor(t.Context(), plainFile(t), filestore.DownloadLinkOptions{}, nil)
	if !errors.Is(err, filestore.ErrDownloadLinkUnavailable) {
		t.Fatalf("err = %v, want ErrDownloadLinkUnavailable", err)
	}
}
