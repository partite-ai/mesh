package rest

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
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

func (p oneBuiltMesh) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error) {
	return "m1", p.m, "v1", nil
}

func (oneBuiltMesh) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	return "m1", "v1", nil
}

func (p oneBuiltMesh) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*mesh.Mesh, error) {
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
// not attach is refused.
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
	store, db := setupConversationStore(t)
	api := NewConversationAPI(db, oneBuiltMesh{m}, store, runtime.NewAssetStore(db), fixedBoundaries{}, runtime.NewBoundaryDecisionStore(db))
	convo, err := tx.DoTx(context.Background(), db, &tx.Opts{}, func(ctx context.Context) (*runtime.Conversation, error) {
		return store.NewConversation(ctx, "m1", "v1")
	})
	if err != nil {
		t.Fatal(err)
	}

	send := func(named string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("params", `{"input":{"file":{"$ref":"attachment://`+named+`"}}}`)
		part, _ := w.CreateFormFile("attachments", "a.txt")
		_, _ = part.Write([]byte("hello"))
		_ = w.Close()
		r := httptest.NewRequest(http.MethodPost, "/conversations/"+convo.ID()+"/requests", &body)
		r.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, r)
		return rec
	}

	rec := send("a.txt")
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

	if rec := send("b.txt"); rec.Code != http.StatusBadRequest {
		t.Errorf("an alias for a file not attached got status %d: %s", rec.Code, rec.Body)
	}
}
