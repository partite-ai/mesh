package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/optional"
)

// meshesFromIDs is a MeshProvider that only parses the mesh ID it is given,
// as the real ones do first.
type meshesFromIDs struct{}

func (meshesFromIDs) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error) {
	_, err := common.ParseID[convdb.Conversation](string(meshID.Value()))
	return "", nil, "", err
}

func (meshesFromIDs) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*mesh.Mesh, error) {
	return nil, nil
}

// A mesh ID that does not parse names no mesh, so starting a conversation on
// it is not found, as a conversation ID that does not parse is.
func TestStartOnAMeshIDThatDoesNotParse(t *testing.T) {
	store, db := setupConversationStore(t)
	api := NewConversationAPI(db, meshesFromIDs{}, store, nil, nil, nil)
	r := httptest.NewRequest(http.MethodPost, "/conversations", strings.NewReader(`{"mesh":{"id":"nonsense","draft":true}}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("status %d, %s: %s; want a 404 problem", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
}
