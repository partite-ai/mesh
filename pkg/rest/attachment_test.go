package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/mesh/inmemory"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// oneBuiltMesh is a MeshProvider of one mesh version, the mesh given.
type oneBuiltMesh struct{ m *mesh.Mesh }

func (p oneBuiltMesh) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*meshgraph.Graph, error) {
	return &meshgraph.Graph{MeshID: "m1", VersionID: "v1"}, nil
}

func (oneBuiltMesh) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	return "m1", "v1", nil
}

func (p oneBuiltMesh) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*meshgraph.Graph, error) {
	return &meshgraph.Graph{MeshID: "m1", VersionID: meshVersionID}, nil
}

func (p oneBuiltMesh) BuildMesh(*meshgraph.Graph) (*mesh.Mesh, error) {
	return p.m, nil
}

// droppedWork is a dispatcher that runs nothing, for a test of how a request
// starts.
type droppedWork struct{}

func (droppedWork) Dispatch(context.Context, conversation.Conversation, conversation.RequestID, checkpoint.ResumeToken, time.Time) error {
	return nil
}

// A file attached to a request is named in its input by an alias, which
// becomes the resource the file became before the input is checked, so a
// field typed for a resource takes it. An alias for a file the request did
// not attach is refused, and so are a reference to a resource that is not
// there and an input of the wrong type. The files of a refused request are
// not stored.
func TestAnAttachedFileFillsAFieldTypedForAResource(t *testing.T) {
	var b mesh.Builder
	agent := b.AddAgentNode("agent", &serializable.TMap{Properties: serializable.TProperties{
		{Name: "file", Type: &serializable.TReference{ReferenceType: "resource"}, Required: true},
	}}, "test agent", "", nil, 0, nil)
	b.AddInput("ask", "ask", agent, &mesh.ResponseDescription{
		Name:        "answer",
		MessageType: &serializable.TMap{Properties: serializable.TProperties{{Name: "text", Type: &serializable.TString{}}}},
	})
	m, err := b.Build(modeltest.NewScript(), externaltool.NewSchemeToolExecutor(nil), inmemory.NewCheckpointer(), droppedWork{}, nil, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	blobDir := t.TempDir()
	store, db, assets := setupConversationStoreWithAssets(t, blobDir)
	api := NewConversationAPI(db, oneBuiltMesh{m}, store, assets, fixedBoundaries{}, runtime.NewBoundaryDecisionStore(db))
	convo, err := tx.DoTx(context.Background(), db, &tx.Opts{}, func(ctx context.Context) (*runtime.Conversation, error) {
		return store.NewConversation(ctx, "m1", "v1")
	})
	if err != nil {
		t.Fatal(err)
	}

	send := func(input string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("params", `{"input":`+input+`}`)
		part, _ := w.CreateFormFile("attachments", "a.txt")
		_, _ = part.Write([]byte("hello"))
		_ = w.Close()
		r := httptest.NewRequest(http.MethodPost, "/conversations/"+convo.ID()+"/requests", &body)
		r.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, r)
		return rec
	}

	rec := send(`{"file":{"$ref":"attachment://a.txt"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	requestID := strings.TrimPrefix(rec.Header().Get("Location"), "requests/")
	request, err := tx.DoTx(context.Background(), db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (serializable.Value, error) {
		stored, err := store.Get(ctx, convo.ID())
		if err != nil {
			return nil, err
		}
		got, err := stored.GetRequest(ctx, conversation.RequestID(requestID))
		if err != nil {
			return nil, err
		}
		return got.Request, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if file, _ := serializable.GetMapValue[serializable.VReference](request, "file"); file == nil || file.Type() != "resource" {
		t.Errorf("the request's file is %#v, want a resource reference", file)
	}

	// The file's bytes are kept in the blob store, and come back from it.
	r := httptest.NewRequest(http.MethodGet, "/conversations/"+convo.ID()+"/resources/r1/content", nil)
	content := httptest.NewRecorder()
	api.ServeHTTP(content, r)
	if content.Code != http.StatusOK || content.Body.String() != "hello" {
		t.Errorf("the file's content: status %d, %q; want 200, hello", content.Code, content.Body)
	}

	if rec := send(`{"file":{"$ref":"attachment://b.txt"}}`); rec.Code != http.StatusBadRequest {
		t.Errorf("an alias for a file not attached got status %d: %s", rec.Code, rec.Body)
	}
	if rec := send(`{"file":{"$ref":"resource://r9"}}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a reference to a resource that is not there got status %d: %s", rec.Code, rec.Body)
	}
	if rec := send(`{"file":"a.txt"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("an input of the wrong type got status %d: %s", rec.Code, rec.Body)
	}
	blobs := 0
	err = filepath.WalkDir(blobDir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			blobs++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if blobs != 1 {
		t.Errorf("the blob store holds %d blobs, want only the accepted request's file", blobs)
	}
}

// fullAssetStore refuses every file, as the store of an owner with no room
// left does.
type fullAssetStore struct{ asset.AssetStore }

func (fullAssetStore) StoreAsset(context.Context, *asset.AssetInfo) (asset.Asset, error) {
	return nil, errors.WithMessage(errors.ErrStorageFull, "There is no room left. Delete files to make room.")
}

// A file the asset store has no room for is refused with 507 and the store's
// message, which says how to make room.
func TestAFileWithNoRoomIsRefusedWithInsufficientStorage(t *testing.T) {
	var b mesh.Builder
	agent := b.AddAgentNode("agent", &serializable.TMap{Properties: serializable.TProperties{
		{Name: "file", Type: &serializable.TReference{ReferenceType: "resource"}, Required: true},
	}}, "test agent", "", nil, 0, nil)
	b.AddInput("ask", "ask", agent, &mesh.ResponseDescription{
		Name:        "answer",
		MessageType: &serializable.TMap{Properties: serializable.TProperties{{Name: "text", Type: &serializable.TString{}}}},
	})
	m, err := b.Build(modeltest.NewScript(), externaltool.NewSchemeToolExecutor(nil), inmemory.NewCheckpointer(), droppedWork{}, nil, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	store, db, assets := setupConversationStoreWithAssets(t, t.TempDir())
	api := NewConversationAPI(db, oneBuiltMesh{m}, store, fullAssetStore{assets}, fixedBoundaries{}, runtime.NewBoundaryDecisionStore(db))
	convo, err := tx.DoTx(context.Background(), db, &tx.Opts{}, func(ctx context.Context) (*runtime.Conversation, error) {
		return store.NewConversation(ctx, "m1", "v1")
	})
	if err != nil {
		t.Fatal(err)
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("params", `{"input":{"file":{"$ref":"attachment://a.txt"}}}`)
	part, _ := w.CreateFormFile("attachments", "a.txt")
	_, _ = part.Write([]byte("hello"))
	_ = w.Close()
	r := httptest.NewRequest(http.MethodPost, "/conversations/"+convo.ID()+"/requests", &body)
	r.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, r)

	if rec.Code != http.StatusInsufficientStorage {
		t.Errorf("status %d, want 507", rec.Code)
	}
	var problem struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	if problem.Detail != "There is no room left. Delete files to make room." {
		t.Errorf("detail = %q, want the store's message", problem.Detail)
	}
}
