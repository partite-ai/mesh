package blob_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/transfer"
)

// With a backend that can't make URLs, an upload URL takes a PUT of exactly
// its size and digest as the pending blob, and a download URL serves a blob's
// content, whether it is in the backend or kept in its record. A pending blob
// has no download URL. Grants name what they move, and hold no content.
func TestBlobsAreTransferredByTheServersOwnURLs(t *testing.T) {
	grants := &grantRecorder{MemGrantStore: transfer.NewMemGrantStore()}
	store, db, _, transfers := newStore(t, grants)
	mux := http.NewServeMux()
	transfers.Mount(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	base, _ := url.Parse(server.URL)
	ctx := baseurl.WithBaseURL(t.Context(), base)

	put := func(target, body string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	get := func(target string) string {
		t.Helper()
		resp, err := http.Get(target)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d", target, resp.StatusCode)
		}
		return string(got)
	}

	target := store.CreatePendingUpload(5, optional.Of(digestOf("hello")))
	upload, _, err := target.UploadURL(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status := put(upload.URL, "hello!"); status != http.StatusBadRequest {
		t.Errorf("a body of the wrong size: status %d, want 400", status)
	}
	if status := put(upload.URL, "hellO"); status != http.StatusBadRequest {
		t.Errorf("a body with the wrong digest: status %d, want 400", status)
	}
	if status := put(upload.URL, "hello"); status != http.StatusCreated {
		t.Fatalf("the upload: status %d, want 201", status)
	}
	if got := string(grants.last.Payload); got != fmt.Sprintf(`{"uploadID":%q,"size":5,"sha256":%q}`, target.ID(), digestOf("hello")) {
		t.Errorf("the upload grant holds %s, want the upload's ID, size and digest", got)
	}
	if _, err := store.PendingBlob(target.ID()).DownloadURL(ctx); err == nil {
		t.Error("a pending blob has a download URL")
	}

	// newStore keeps content of more than 4 bytes in the backend. A download
	// grant names the blob only, however its content is kept.
	for _, content := range []string{"hi", "hello there"} {
		type made struct {
			id   convdb.BlobID
			link string
		}
		got, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (made, error) {
			id, err := store.PutBytes(ctx, []byte(content))
			if err != nil {
				return made{}, err
			}
			h, err := store.OpenHandle(ctx, id)
			if err != nil {
				return made{}, err
			}
			link, err := h.DownloadURL(ctx)
			return made{id, link}, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if payload := string(grants.last.Payload); payload != fmt.Sprintf(`{"blobID":%d}`, got.id) {
			t.Errorf("%q: the download grant holds %s, want the blob's ID", content, payload)
		}
		if downloaded := get(got.link); downloaded != content {
			t.Errorf("%q downloads %q", content, downloaded)
		}
	}
}

// grantRecorder keeps the last grant issued.
type grantRecorder struct {
	*transfer.MemGrantStore
	last transfer.Grant
}

func (g *grantRecorder) Issue(ctx context.Context, grant transfer.Grant, ttl time.Duration) (string, time.Time, error) {
	g.last = grant
	return g.MemGrantStore.Issue(ctx, grant, ttl)
}

// linkingBackend is a file backend that makes URLs, as S3 does.
type linkingBackend struct {
	*file.Store
}

func (linkingBackend) PendingBlobUploadURL(context.Context, string, int64, optional.Optional[string], time.Duration) (blob.UploadURL, error) {
	return blob.UploadURL{}, errors.New("not used")
}

func (linkingBackend) BlobDownloadURL(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://bucket.example/" + key, nil
}

// A blob in a backend that makes URLs has a direct download URL, which
// DownloadURL gives too. A blob kept in its record has none: only the server
// can serve it.
func TestABlobInTheBackendHasADirectDownloadURL(t *testing.T) {
	_, db, backend, transfers := newStore(t, transfer.NewMemGrantStore())
	store := blob.NewStore(db, convdb.NewBlobQueries(db), linkingBackend{backend}, 4, transfers, convdb.BlobContentStoreName)
	for _, content := range []string{"hi", "hello there"} {
		_, err := tx.DoTx(t.Context(), db, nil, func(ctx context.Context) (struct{}, error) {
			id, err := store.PutBytes(ctx, []byte(content))
			if err != nil {
				return struct{}{}, err
			}
			h, err := store.OpenHandle(ctx, id)
			if err != nil {
				return struct{}{}, err
			}
			direct, ok, err := h.DirectDownloadURL(ctx)
			if err != nil {
				return struct{}{}, err
			}
			inBackend := len(content) > 4
			if ok != inBackend || ok && !strings.HasPrefix(direct, "https://bucket.example/") {
				t.Errorf("%q: direct download URL %q, %v; want one only in the backend", content, direct, ok)
			}
			if inBackend {
				if link, err := h.DownloadURL(ctx); err != nil || link != direct {
					t.Errorf("%q: download URL %q, %v; want the direct one", content, link, err)
				}
			}
			return struct{}{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
