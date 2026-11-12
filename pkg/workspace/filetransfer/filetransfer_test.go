package filetransfer_test

import (
	"context"
	"database/sql"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/filestore/disk"
	fstransfer "github.com/partite-ai/mesh/pkg/filestore/filetransfer"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/workspace"
	"github.com/partite-ai/mesh/pkg/workspace/filetransfer"
	"github.com/partite-ai/modelg"
	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

var registerStdlibOnce sync.Once

const fileBody = "the bytes that should come back down the link"

// TestFallbackRoundTrip covers the path that only needs a plain fs.FS:
// the issuer records a grant, and the handler redeems the token in the
// URL — with no API key, cookie, or header from the issuing client — and
// streams the file.
func TestFallbackRoundTrip(t *testing.T) {
	h := newHarness(t, nil)

	wsID := h.createWorkspace(t, "fallback", configuration.WorkspaceScopeGlobal)
	h.writeFile(t, wsID, "", "notes.txt", fileBody)

	link := h.issue(t, wsID, "", "notes.txt")

	if !strings.HasPrefix(link.URL, "https://mesh.example/"+strings.TrimPrefix(fstransfer.DownloadMountPath, "/")+"/") {
		t.Fatalf("URL %q does not point at the fallback handler", link.URL)
	}
	if link.FileName != "notes.txt" {
		t.Fatalf("FileName = %q, want notes.txt", link.FileName)
	}
	if link.SizeBytes == nil || *link.SizeBytes != int64(len(fileBody)) {
		t.Fatalf("SizeBytes = %v, want %d", link.SizeBytes, len(fileBody))
	}
	if link.ExpiresAt.Before(time.Now()) {
		t.Fatalf("ExpiresAt %v is already past", link.ExpiresAt)
	}

	resp := h.get(t, link.URL)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != fileBody {
		t.Fatalf("body = %q, want %q", body, fileBody)
	}
	// The grant carries no filename; this is the disk file naming itself
	// all the way through the handler.
	if got := resp.Header.Get("Content-Disposition"); got != `attachment; filename=notes.txt` {
		t.Fatalf("Content-Disposition = %q", got)
	}
}

// TestFallbackNoAuthorizationCarriesOver is the property the whole
// feature exists for: the link works from a client that shares nothing
// with the one that asked for it.
func TestFallbackNoAuthorizationCarriesOver(t *testing.T) {
	h := newHarness(t, nil)
	wsID := h.createWorkspace(t, "bare", configuration.WorkspaceScopeGlobal)
	h.writeFile(t, wsID, "", "notes.txt", fileBody)

	link := h.issue(t, wsID, "", "notes.txt")

	// A fresh request with no cookie jar, no Authorization header, and
	// no Referer — everything a separate download process would lack.
	req, err := http.NewRequest(http.MethodGet, link.URL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != fileBody {
		t.Fatalf("body = %q, want %q", rec.Body.String(), fileBody)
	}
}

// TestConversationScopedFile checks a grant carries the conversation
// segment, so redemption lands in the same subtree the link was made
// from rather than the workspace's global one.
func TestConversationScopedFile(t *testing.T) {
	h := newHarness(t, nil)
	wsID := h.createWorkspace(t, "per-conversation", configuration.WorkspaceScopeConversation)
	h.writeFile(t, wsID, "conv-a", "notes.txt", fileBody)
	h.writeFile(t, wsID, "conv-b", "notes.txt", "conv-b's very different bytes")

	link := h.issue(t, wsID, "conv-a", "notes.txt")

	resp := h.get(t, link.URL)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != fileBody {
		t.Fatalf("body = %q, want conv-a's content %q", body, fileBody)
	}
}

// TestExpiredTokenIsNotFound checks that the time limit is real, and
// that an expired token is indistinguishable from one that never
// existed.
func TestExpiredTokenIsNotFound(t *testing.T) {
	h := newHarness(t, nil)
	h.issuer = filetransfer.NewIssuer(h.grants, time.Nanosecond)

	wsID := h.createWorkspace(t, "expiring", configuration.WorkspaceScopeGlobal)
	h.writeFile(t, wsID, "", "notes.txt", fileBody)

	link := h.issue(t, wsID, "", "notes.txt")
	time.Sleep(time.Millisecond)

	resp := h.get(t, link.URL)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for an expired token", resp.StatusCode)
	}
}

func TestUnknownTokenIsNotFound(t *testing.T) {
	h := newHarness(t, nil)

	resp := h.get(t, "https://mesh.example"+fstransfer.DownloadMountPath+"/not-a-real-token")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestFolderIsRejected(t *testing.T) {
	h := newHarness(t, nil)
	wsID := h.createWorkspace(t, "folders", configuration.WorkspaceScopeGlobal)
	h.writeFile(t, wsID, "", "notes.txt", fileBody)

	wsp := h.loadWorkspace(t, wsID)
	_, err := h.issuer.IssueDownload(context.Background(), wsp, workspace.AccessContext{}, ".", h.baseURL)
	if err == nil {
		t.Fatal("Issue on the workspace root succeeded, want an error")
	}
}

// TestBackendMintsItsOwnLink covers the extension path: a file that
// implements filestore.DownloadLinker supplies the URL itself, and no
// grant is recorded because nothing will come back through the handler.
func TestBackendMintsItsOwnLink(t *testing.T) {
	backend := &fakeBackend{link: &filestore.DownloadLink{
		URL:       "https://cdn.example/signed/notes.txt?sig=abc",
		ExpiresAt: time.Now().Add(time.Minute),
	}}
	h := newHarness(t, backend)

	wsID := h.createWorkspace(t, "linking", configuration.WorkspaceScopeGlobal)
	link := h.issue(t, wsID, "", "notes.txt")

	if link.URL != backend.link.URL {
		t.Fatalf("URL = %q, want the backend's own link %q", link.URL, backend.link.URL)
	}
	if backend.lastOpts.FileName != "notes.txt" {
		t.Fatalf("backend got FileName %q, want notes.txt", backend.lastOpts.FileName)
	}
	if backend.lastOpts.TTL != filetransfer.DefaultTTL {
		t.Fatalf("backend got TTL %v, want %v", backend.lastOpts.TTL, filetransfer.DefaultTTL)
	}
	if n := h.grants.Len(); n != 0 {
		t.Fatalf("%d grants recorded, want 0 — the backend's link needs no handler", n)
	}
}

// TestBackendDeclinesFallsBack covers a backend that could link in
// principle but can't right now — an S3 store with no presigner, say.
func TestBackendDeclinesFallsBack(t *testing.T) {
	h := newHarness(t, &fakeBackend{err: filestore.ErrDownloadLinkUnavailable})

	wsID := h.createWorkspace(t, "declining", configuration.WorkspaceScopeGlobal)
	link := h.issue(t, wsID, "", "notes.txt")

	if !strings.Contains(link.URL, fstransfer.DownloadMountPath) {
		t.Fatalf("URL = %q, want the fallback handler", link.URL)
	}
	if n := h.grants.Len(); n != 1 {
		t.Fatalf("%d grants recorded, want 1", n)
	}
}

// TestTokensAreUnguessable checks the tokens carry real entropy and
// never repeat, since the token is the only credential on the URL.
func TestTokensAreUnguessable(t *testing.T) {
	ctx := context.Background()
	store := filetransfer.NewMemGrantStore(nil, nil)

	seen := make(map[string]struct{}, 512)
	for range 512 {
		token, _, err := store.Issue(ctx, filetransfer.Grant{Path: "notes.txt"}, time.Minute)
		if err != nil {
			t.Fatalf("Issue: %v", err)
		}
		if len(token) < 40 {
			t.Fatalf("token %q is only %d chars; too little entropy to stand alone", token, len(token))
		}
		if _, dup := seen[token]; dup {
			t.Fatalf("token %q issued twice", token)
		}
		seen[token] = struct{}{}
	}
}

// --- harness ---

type harness struct {
	txDB    *tx.DB
	reg     *workspace.Registry
	grants  *countingStore
	issuer  *filetransfer.Issuer
	mux     *http.ServeMux
	baseURL *url.URL
	backend filestore.Backend
}

// newHarness builds a workspace registry over backend (or a disk-backed
// one when nil), an issuer, and a mux with the handler mounted.
func newHarness(t *testing.T, backend filestore.Backend) *harness {
	t.Helper()
	registerStdlibOnce.Do(pkgsqlite.RegisterStdlibFunctions)

	dbURL := "file:" + t.TempDir() + "/ws.db?_pragma=foreign_keys(1)"
	migrator, err := sql.Open("sqlite", dbURL)
	if err != nil {
		t.Fatalf("open migrator: %v", err)
	}
	if err := confmigrations.Migrate(migrator, "sqlite", nil, nil); err != nil {
		t.Fatalf("conf migrate: %v", err)
	}
	if err := convmigrations.Migrate(migrator, "sqlite"); err != nil {
		t.Fatalf("conv migrate: %v", err)
	}
	migrator.Close()

	pool, err := sqlitex.NewPool(dbURL, sqlitex.PoolOptions{
		PoolSize: 4,
		PrepareConn: pkgsqlite.InitConnection(
			pkgsqlite.ConfigureConnection,
			pkgsqlite.RegisterCustomFunctions,
		),
	})
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	txDB := tx.NewDB(pkgsqlite.NewSqliteTXProvider(modelg.NewSqliteDB(pool)))

	if backend == nil {
		diskBackend, err := disk.New(t.TempDir())
		if err != nil {
			t.Fatalf("filestore: %v", err)
		}
		t.Cleanup(func() { diskBackend.Close() })
		backend = diskBackend
	}

	reg := workspace.NewRegistry(
		configuration.NewWorkspaceQueries(txDB),
		conversation.NewWorkspaceKVQueries(txDB),
		backend,
	)

	grants := &countingStore{inner: filetransfer.NewMemGrantStore(txDB, reg)}

	mux := http.NewServeMux()
	mux.Handle(fstransfer.NewDownloadHandler(grants))
	mux.Handle(fstransfer.NewUploadHandler(grants))

	return &harness{
		txDB:    txDB,
		reg:     reg,
		grants:  grants,
		issuer:  filetransfer.NewIssuer(grants, filetransfer.DefaultTTL),
		mux:     mux,
		baseURL: &url.URL{Scheme: "https", Host: "mesh.example", Path: "/"},
		backend: backend,
	}
}

func (h *harness) createWorkspace(t *testing.T, name string, scope configuration.WorkspaceScope) configuration.WorkspaceID {
	t.Helper()
	id, err := tx.DoTx(context.Background(), h.txDB, nil, func(ctx context.Context) (configuration.WorkspaceID, error) {
		ws, err := configuration.NewWorkspaceQueries(h.txDB).CreateWorkspace(ctx, &configuration.WorkspaceCreateParams{
			Name:  name,
			Scope: scope,
		})
		if err != nil {
			return 0, err
		}
		return ws.ID, nil
	})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return id
}

func (h *harness) loadWorkspace(t *testing.T, id configuration.WorkspaceID) *workspace.Workspace {
	t.Helper()
	wsp, err := tx.DoTx(context.Background(), h.txDB, nil, func(ctx context.Context) (*workspace.Workspace, error) {
		return h.reg.Load(ctx, id)
	})
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	return wsp
}

func (h *harness) writeFile(t *testing.T, id configuration.WorkspaceID, conversationID, name, content string) {
	t.Helper()
	ctx := context.Background()
	wsp := h.loadWorkspace(t, id)

	wsFS, err := wsp.FS(ctx, workspace.AccessContext{ConversationID: conversationID})
	if err != nil {
		t.Fatalf("open workspace FS: %v", err)
	}
	dir, err := wsFS.Open(".")
	if err != nil {
		t.Fatalf("open root: %v", err)
	}
	defer dir.Close()

	f, err := dir.(filestore.OpenAter).OpenAt(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	defer f.Close()
	if _, err := io.WriteString(f.(io.Writer), content); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func (h *harness) issue(t *testing.T, id configuration.WorkspaceID, conversationID, name string) filetransfer.DownloadLink {
	t.Helper()
	wsp := h.loadWorkspace(t, id)
	link, err := h.issuer.IssueDownload(
		context.Background(),
		wsp,
		workspace.AccessContext{ConversationID: conversationID},
		name,
		h.baseURL,
	)
	if err != nil {
		t.Fatalf("issue link: %v", err)
	}
	return link
}

func (h *harness) get(t *testing.T, rawURL string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	return rec.Result()
}

// countingStore wraps a MemGrantStore so a test can assert that the
// extension path recorded no grant at all.
type countingStore struct {
	inner  *filetransfer.MemGrantStore
	mu     sync.Mutex
	issued int
}

func (s *countingStore) Issue(ctx context.Context, g filetransfer.Grant, ttl time.Duration) (string, time.Time, error) {
	s.mu.Lock()
	s.issued++
	s.mu.Unlock()
	return s.inner.Issue(ctx, g, ttl)
}

func (s *countingStore) RedeemDownload(ctx context.Context, token string) (fs.File, bool) {
	return s.inner.RedeemDownload(ctx, token)
}

func (s *countingStore) RedeemUpload(ctx context.Context, token string) (fs.File, string, bool) {
	return s.inner.RedeemUpload(ctx, token)
}

func (s *countingStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.issued
}

// fakeBackend serves one file whose handle implements
// filestore.DownloadLinker, standing in for an S3-style store.
type fakeBackend struct {
	link     *filestore.DownloadLink
	err      error
	lastOpts filestore.DownloadLinkOptions
}

func (b *fakeBackend) Open(ctx context.Context, ns filestore.Namespace) (filestore.FS, error) {
	return &linkingFS{backend: b, FS: fstest.MapFS{"notes.txt": &fstest.MapFile{Data: []byte(fileBody)}}}, nil
}

func (b *fakeBackend) RemoveNamespace(ctx context.Context, ns filestore.Namespace) error {
	return nil
}

type linkingFS struct {
	fs.FS
	backend *fakeBackend
}

func (f *linkingFS) Close() error { return nil }

func (f *linkingFS) Open(name string) (fs.File, error) {
	inner, err := f.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return &linkingFile{File: inner, backend: f.backend}, nil
}

type linkingFile struct {
	fs.File
	backend *fakeBackend
}

func (f *linkingFile) DownloadLink(ctx context.Context, opts filestore.DownloadLinkOptions) (filestore.DownloadLink, error) {
	f.backend.lastOpts = opts
	if f.backend.err != nil {
		return filestore.DownloadLink{}, f.backend.err
	}
	return *f.backend.link, nil
}

func (h *harness) issueUpload(t *testing.T, id configuration.WorkspaceID, conversationID, name string) filetransfer.UploadLink {
	t.Helper()
	link, err := h.issuer.IssueUpload(context.Background(), h.loadWorkspace(t, id), workspace.AccessContext{ConversationID: conversationID}, name, h.baseURL)
	if err != nil {
		t.Fatalf("issue upload link: %v", err)
	}
	return link
}

// put sends body to rawURL chunked, with no length, as a client streaming
// a body of unknown size does.
func (h *harness) put(t *testing.T, rawURL string, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, rawURL, io.NopCloser(strings.NewReader(body)))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.ContentLength = -1
	req.TransferEncoding = []string{"chunked"}
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	return rec.Result()
}

// An upload link makes the file from a chunked PUT, with nothing from the
// client that asked for it, in the conversation's files when it was asked
// for one.
func TestUploadRoundTrip(t *testing.T) {
	h := newHarness(t, nil)
	wsID := h.createWorkspace(t, "per-conversation", configuration.WorkspaceScopeConversation)

	link := h.issueUpload(t, wsID, "conv-1", "notes.txt")
	if !strings.HasPrefix(link.URL, "https://mesh.example"+fstransfer.UploadMountPath+"/") {
		t.Fatalf("URL %q does not point at the upload handler", link.URL)
	}
	resp := h.put(t, link.URL, fileBody)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}

	got := h.get(t, h.issue(t, wsID, "conv-1", "notes.txt").URL)
	defer got.Body.Close()
	body, _ := io.ReadAll(got.Body)
	if string(body) != fileBody {
		t.Fatalf("uploaded %q, want %q", body, fileBody)
	}
	if _, err := h.issuer.IssueDownload(context.Background(), h.loadWorkspace(t, wsID), workspace.AccessContext{ConversationID: "conv-2"}, "notes.txt", h.baseURL); err == nil {
		t.Error("the file is in another conversation's files too")
	}
}

// An upload token can't download, and a download token can't upload.
func TestUploadAndDownloadTokensDontMix(t *testing.T) {
	h := newHarness(t, nil)
	wsID := h.createWorkspace(t, "mixed", configuration.WorkspaceScopeGlobal)
	h.writeFile(t, wsID, "", "existing.txt", fileBody)

	uploadLink := h.issueUpload(t, wsID, "", "new.txt")
	uploadToken := uploadLink.URL[strings.LastIndex(uploadLink.URL, "/")+1:]
	if resp := h.get(t, "https://mesh.example"+fstransfer.DownloadMountPath+"/"+uploadToken); resp.StatusCode != http.StatusNotFound {
		t.Errorf("downloading with an upload token: status %d, want 404", resp.StatusCode)
	}

	downloadLink := h.issue(t, wsID, "", "existing.txt")
	downloadToken := downloadLink.URL[strings.LastIndex(downloadLink.URL, "/")+1:]
	if resp := h.put(t, "https://mesh.example"+fstransfer.UploadMountPath+"/"+downloadToken, "overwritten"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("uploading with a download token: status %d, want 404", resp.StatusCode)
	}
}

// A link isn't issued for a file that exists, and a file made after the
// link was issued isn't replaced.
func TestUploadNeverReplacesAFile(t *testing.T) {
	h := newHarness(t, nil)
	wsID := h.createWorkspace(t, "existing", configuration.WorkspaceScopeGlobal)
	h.writeFile(t, wsID, "", "existing.txt", fileBody)

	if _, err := h.issuer.IssueUpload(context.Background(), h.loadWorkspace(t, wsID), workspace.AccessContext{}, "existing.txt", h.baseURL); err == nil {
		t.Error("issued an upload link for a file that exists")
	}

	link := h.issueUpload(t, wsID, "", "later.txt")
	h.writeFile(t, wsID, "", "later.txt", fileBody)
	if resp := h.put(t, link.URL, "replaced"); resp.StatusCode != http.StatusConflict {
		t.Errorf("status = %d, want 409", resp.StatusCode)
	}
	got := h.get(t, h.issue(t, wsID, "", "later.txt").URL)
	defer got.Body.Close()
	if body, _ := io.ReadAll(got.Body); string(body) != fileBody {
		t.Errorf("the file holds %q, want it untouched", body)
	}
}
