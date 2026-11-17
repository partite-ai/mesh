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
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confmigrations "github.com/partite-ai/mesh/pkg/datastore/configuration/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	convmigrations "github.com/partite-ai/mesh/pkg/datastore/conversation/migrations"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/filestore/disk"
	pkgsqlite "github.com/partite-ai/mesh/pkg/sqlite"
	"github.com/partite-ai/mesh/pkg/transfer"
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

	if !strings.HasPrefix(link.URL, "https://mesh.example/"+strings.TrimPrefix(transfer.DownloadMountPath, "/")+"/") {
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

func TestUnknownTokenIsNotFound(t *testing.T) {
	h := newHarness(t, nil)

	resp := h.get(t, "https://mesh.example"+transfer.DownloadMountPath+"/not-a-real-token")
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
	_, err := h.issuer.IssueDownload(h.ctx, wsp, workspace.AccessContext{}, ".")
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

	if !strings.Contains(link.URL, transfer.DownloadMountPath) {
		t.Fatalf("URL = %q, want the fallback handler", link.URL)
	}
	if n := h.grants.Len(); n != 1 {
		t.Fatalf("%d grants recorded, want 1", n)
	}
}

// --- harness ---

type harness struct {
	txDB    *tx.DB
	reg     *workspace.Registry
	grants  *countingStore
	issuer  *filetransfer.Issuer
	mux     *http.ServeMux
	backend filestore.Backend
	// ctx has the base URL links are made under.
	ctx context.Context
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

	grants := &countingStore{inner: transfer.NewMemGrantStore()}
	transfers := transfer.NewService(grants)
	transfers.Register(filetransfer.ContentStoreName, filetransfer.NewContentStore(txDB, reg))

	mux := http.NewServeMux()
	transfers.Mount(mux)

	return &harness{
		txDB:    txDB,
		reg:     reg,
		grants:  grants,
		issuer:  filetransfer.NewIssuer(transfers, filetransfer.DefaultTTL),
		mux:     mux,
		backend: backend,
		ctx:     baseurl.WithBaseURL(context.Background(), &url.URL{Scheme: "https", Host: "mesh.example", Path: "/"}),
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
	link, err := h.issuer.IssueDownload(h.ctx, wsp, workspace.AccessContext{ConversationID: conversationID}, name)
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
	inner  *transfer.MemGrantStore
	mu     sync.Mutex
	issued int
}

func (s *countingStore) Issue(ctx context.Context, g transfer.Grant, ttl time.Duration) (string, time.Time, error) {
	s.mu.Lock()
	s.issued++
	s.mu.Unlock()
	return s.inner.Issue(ctx, g, ttl)
}

func (s *countingStore) Redeem(ctx context.Context, token string) (transfer.Grant, bool) {
	return s.inner.Redeem(ctx, token)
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
	link, err := h.issuer.IssueUpload(h.ctx, h.loadWorkspace(t, id), workspace.AccessContext{ConversationID: conversationID}, name)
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
	if !strings.HasPrefix(link.URL, "https://mesh.example"+transfer.UploadMountPath+"/") {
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
	if _, err := h.issuer.IssueDownload(h.ctx, h.loadWorkspace(t, wsID), workspace.AccessContext{ConversationID: "conv-2"}, "notes.txt"); err == nil {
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
	if resp := h.get(t, "https://mesh.example"+transfer.DownloadMountPath+"/"+uploadToken); resp.StatusCode != http.StatusNotFound {
		t.Errorf("downloading with an upload token: status %d, want 404", resp.StatusCode)
	}

	downloadLink := h.issue(t, wsID, "", "existing.txt")
	downloadToken := downloadLink.URL[strings.LastIndex(downloadLink.URL, "/")+1:]
	if resp := h.put(t, "https://mesh.example"+transfer.UploadMountPath+"/"+downloadToken, "overwritten"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("uploading with a download token: status %d, want 404", resp.StatusCode)
	}
}

// A link isn't issued for a file that exists, and a file made after the
// link was issued isn't replaced.
func TestUploadNeverReplacesAFile(t *testing.T) {
	h := newHarness(t, nil)
	wsID := h.createWorkspace(t, "existing", configuration.WorkspaceScopeGlobal)
	h.writeFile(t, wsID, "", "existing.txt", fileBody)

	if _, err := h.issuer.IssueUpload(h.ctx, h.loadWorkspace(t, wsID), workspace.AccessContext{}, "existing.txt"); err == nil {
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

// An upload the client stops sending fails with 400 and leaves no file.
func TestUploadCutOffLeavesNoFile(t *testing.T) {
	h := newHarness(t, nil)
	wsID := h.createWorkspace(t, "cut-off", configuration.WorkspaceScopeGlobal)
	link := h.issueUpload(t, wsID, "", "notes.txt")

	req := httptest.NewRequest(http.MethodPut, link.URL, &cutOffBody{})
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	if _, err := h.issuer.IssueDownload(h.ctx, h.loadWorkspace(t, wsID), workspace.AccessContext{}, "notes.txt"); err == nil {
		t.Error("the partly written file is still there")
	}
}

// An upload the file store has no room for fails with 507 and leaves no
// file.
func TestUploadPastTheQuotaLeavesNoFile(t *testing.T) {
	dir := &folder{room: 3 << 20, files: map[string]*strings.Builder{}}
	h := newHarness(t, quotaBackend{dir})
	wsID := h.createWorkspace(t, "full", configuration.WorkspaceScopeGlobal)
	link := h.issueUpload(t, wsID, "", "notes.txt")

	if resp := h.put(t, link.URL, strings.Repeat("x", 4<<20)); resp.StatusCode != http.StatusInsufficientStorage {
		t.Errorf("status = %d, want 507", resp.StatusCode)
	}
	if _, ok := dir.files["notes.txt"]; ok || len(dir.removed) != 1 {
		t.Errorf("the partly written file is still there (removed %v)", dir.removed)
	}
}

// quotaBackend is a file store of one folder.
type quotaBackend struct{ dir *folder }

func (b quotaBackend) Open(context.Context, filestore.Namespace) (filestore.FS, error) {
	return folderFS{b.dir}, nil
}

func (b quotaBackend) RemoveNamespace(context.Context, filestore.Namespace) error { return nil }

type folderFS struct{ dir *folder }

func (f folderFS) Open(name string) (fs.File, error) {
	if name == "." {
		return f.dir, nil
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

func (f folderFS) Close() error { return nil }

// folder is a folder whose files take at most room bytes, standing in for a
// store with a quota.
type folder struct {
	room    int
	files   map[string]*strings.Builder
	removed []string
}

func (d *folder) Stat() (fs.FileInfo, error) {
	return fstest.MapFS{".": &fstest.MapFile{Mode: fs.ModeDir}}.Stat(".")
}

func (d *folder) Read([]byte) (int, error) { return 0, io.EOF }

func (d *folder) Close() error { return nil }

func (d *folder) OpenAt(name string, flag int, _ fs.FileMode) (fs.File, error) {
	if _, ok := d.files[name]; ok && flag&os.O_EXCL != 0 {
		return nil, fs.ErrExist
	}
	d.files[name] = &strings.Builder{}
	return &quotaFile{folder: d, contents: d.files[name]}, nil
}

func (d *folder) UnlinkAt(name string) error {
	delete(d.files, name)
	d.removed = append(d.removed, name)
	return nil
}

type quotaFile struct {
	fs.File
	folder   *folder
	contents *strings.Builder
}

func (f *quotaFile) Write(p []byte) (int, error) {
	if f.contents.Len()+len(p) > f.folder.room {
		return 0, &fs.PathError{Op: "write", Path: "f", Err: syscall.EDQUOT}
	}
	return f.contents.Write(p)
}

func (f *quotaFile) Close() error { return nil }
