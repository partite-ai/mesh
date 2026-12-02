package rest

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/optional"
)

// meshesFromIDs is a MeshProvider that only parses the mesh ID it is given,
// as the real ones do first.
type meshesFromIDs struct{}

func (meshesFromIDs) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*meshgraph.Graph, error) {
	if _, err := common.ParseID[convdb.Conversation](string(meshID.Value())); err != nil {
		return nil, err
	}
	return &meshgraph.Graph{}, nil
}

func (meshesFromIDs) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	_, err := common.ParseID[convdb.Conversation](string(meshID.Value()))
	return "", "", err
}

func (meshesFromIDs) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*meshgraph.Graph, error) {
	return &meshgraph.Graph{VersionID: meshVersionID}, nil
}

func (meshesFromIDs) BuildMesh(*meshgraph.Graph) (*mesh.Mesh, error) {
	return nil, nil
}

// A mesh ID that does not parse names no mesh, so starting a conversation on
// it is not found, as a conversation ID that does not parse is.
func TestStartOnAMeshIDThatDoesNotParse(t *testing.T) {
	store, db := setupConversationStore(t)
	api := NewConversationAPI(db, meshesFromIDs{}, store, nil, nil, nil)
	r := httptest.NewRequest(http.MethodPost, "/conversations", strings.NewReader(`{"mesh":{"id":"nonsense","latest":true}}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("status %d, %s: %s; want a 404 problem", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
}

// uploadOver writes a multipart body whose attachment is larger than
// maxMultipartMemory, so the form parser keeps it in a temporary file.
func uploadOver(t *testing.T, params string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("params", params); err != nil {
		t.Fatal(err)
	}
	part, err := w.CreateFormFile("attachments", "big.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bytes.Repeat([]byte("x"), 2*maxMultipartMemory)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, w.FormDataContentType()
}

// tempFiles counts the files in the directory the form parser writes to.
func tempFiles(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

// An upload over maxMultipartMemory is kept in a temporary file while the
// request runs, and removed once it returns, whether it was refused or not.
func TestUploadedFilesAreRemoved(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	store, db := setupConversationStore(t)
	api := NewConversationAPI(db, meshesFromIDs{}, store, nil, nil, nil)

	for _, tc := range []struct{ path, params string }{
		{"/conversations", `{"mesh":{"id":"nonsense","latest":true},"input":{"question":"hi"}}`},
		{"/conversations/nonsense/resources", `{}`},
	} {
		body, contentType := uploadOver(t, tc.params)
		r := httptest.NewRequest(http.MethodPost, tc.path, body)
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d: %s; want not found", tc.path, w.Code, w.Body)
		}
		if n := tempFiles(t, dir); n != 0 {
			t.Errorf("%s left %d temporary files", tc.path, n)
		}
	}

	// The handler sees the file, so the removal above is of a file that was
	// there.
	handler := bufferRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tempFiles(t, dir) == 0 {
			t.Error("the form parser kept the attachment in memory, so this test shows nothing")
		}
	}))
	body, contentType := uploadOver(t, `{}`)
	r := httptest.NewRequest(http.MethodPost, "/", body)
	r.Header.Set("Content-Type", contentType)
	handler.ServeHTTP(httptest.NewRecorder(), r)
	if n := tempFiles(t, dir); n != 0 {
		t.Errorf("the request left %d temporary files", n)
	}
}

// eofReader records when its reader has been read to the end.
type eofReader struct {
	io.Reader
	done bool
}

func (e *eofReader) Read(p []byte) (int, error) {
	n, err := e.Reader.Read(p)
	if err == io.EOF {
		e.done = true
	}
	return n, err
}

// A handler opens a transaction, so the body is read from the client before
// the handler runs, and the handler reads the same bytes.
func TestTheBodyIsReadBeforeTheHandlerRuns(t *testing.T) {
	multipartBody, multipartType := uploadOver(t, `{"input":{"question":"hi"}}`)
	for name, tc := range map[string]struct {
		body        io.Reader
		contentType string
	}{
		"json":      {strings.NewReader(`{"input":{"question":"hi"}}`), "application/json"},
		"multipart": {multipartBody, multipartType},
	} {
		t.Run(name, func(t *testing.T) {
			source := &eofReader{Reader: tc.body}
			var body createRequestBody
			handler := bufferRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !source.done {
					t.Error("the handler ran before the body was read")
				}
				if _, resp := readBody(r, &body, true); resp != nil {
					t.Errorf("readBody: %#v", resp)
				}
			}))
			r := httptest.NewRequest(http.MethodPost, "/", source)
			r.Header.Set("Content-Type", tc.contentType)
			handler.ServeHTTP(httptest.NewRecorder(), r)
			if input, _ := parseInput(body.Input); input == nil {
				t.Error("the handler did not read the input")
			}
		})
	}
}

// A body over its limit is refused before the handler runs.
func TestABodyOverItsLimitIsRefusedBeforeTheHandler(t *testing.T) {
	var huge bytes.Buffer
	w := multipart.NewWriter(&huge)
	part, _ := w.CreateFormFile("attachments", "huge.bin")
	_, _ = part.Write(bytes.Repeat([]byte("x"), maxMultipartBodyBytes+1))
	_ = w.Close()

	for name, tc := range map[string]struct {
		body        io.Reader
		contentType string
	}{
		"json":      {bytes.NewReader(bytes.Repeat([]byte(" "), maxJSONBodyBytes+1)), "application/json"},
		"multipart": {&huge, w.FormDataContentType()},
	} {
		t.Run(name, func(t *testing.T) {
			handler := bufferRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Error("the handler ran for a body over its limit")
			}))
			r := httptest.NewRequest(http.MethodPost, "/", tc.body)
			r.Header.Set("Content-Type", tc.contentType)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("status %d: %s; want 413", rec.Code, rec.Body)
			}
		})
	}
}

// contextResponse is a response that records whether the context of the
// handler that made it was done when it was written.
type contextResponse struct {
	ctx         context.Context
	doneOnWrite *bool
}

func (r contextResponse) CanCommit() bool { return true }

func (r contextResponse) WriteResponse(w http.ResponseWriter) {
	*r.doneOnWrite = r.ctx.Err() != nil
	w.WriteHeader(http.StatusOK)
}

// A handler's transaction ends before its response is written, so a client
// that reads slowly doesn't hold it open.
func TestTheTransactionEndsBeforeTheResponseIsWritten(t *testing.T) {
	store, db := setupConversationStore(t)
	api := NewConversationAPI(db, meshesFromIDs{}, store, nil, nil, nil)
	for _, readonly := range []bool{true, false} {
		var doneOnWrite bool
		handler := api.txHandler(func(r *http.Request) response {
			return contextResponse{ctx: r.Context(), doneOnWrite: &doneOnWrite}
		}, readonly)
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
		if !doneOnWrite {
			t.Errorf("read only %v: the transaction was still open when the response was written", readonly)
		}
	}
}
