package rest

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/optional"
)

// noMeshVersions is a MeshProvider that finds no mesh version.
type noMeshVersions struct{}

func (noMeshVersions) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*meshgraph.Graph, error) {
	return nil, sql.ErrNoRows
}

func (noMeshVersions) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*meshgraph.Graph, error) {
	return &meshgraph.Graph{}, nil
}

func (noMeshVersions) BuildMesh(*meshgraph.Graph) (*mesh.Mesh, error) {
	return nil, nil
}

func (noMeshVersions) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	return "", "", nil
}

// labeledDestination is a webhook destination that sends to the mesh version
// with the label "gone".
type labeledDestination struct{}

func (labeledDestination) ResolveWebhookDestination(ctx context.Context, externalID string) (WebhookDestinationExecutor, webhook.RequestHandler, error) {
	executor := func(ctx context.Context, invoke func(context.Context, optional.Optional[mesh.ID], optional.Optional[string], string, optional.Optional[mesh.RouteID]) (conversation.RequestID, error)) (conversation.RequestID, error) {
		return invoke(ctx, optional.Of(mesh.ID("m1")), optional.Of("gone"), "input", optional.Optional[mesh.RouteID]{})
	}
	return executor, webhook.NewSimpleRequestHandler(1024), nil
}

// A webhook destination can name a label that no version has. Then the
// webhook call is not found.
func TestWebhookToAMissingMeshVersionIsNotFound(t *testing.T) {
	api := NewWebhooksAPI(labeledDestination{}, noMeshVersions{}, nil)
	r := httptest.NewRequest(http.MethodPost, "/webhooks/d1", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Errorf("status %d: %s; want 404", w.Code, w.Body)
	}
}

// A body that isn't a JSON object is refused, and only its type is logged:
// the body is the sender's data.
func TestABodyThatIsNotAnObjectIsNotLogged(t *testing.T) {
	api := NewWebhooksAPI(labeledDestination{}, noMeshVersions{}, nil)
	var logs strings.Builder
	r := httptest.NewRequest(http.MethodPost, "/webhooks/d1", strings.NewReader(`["s3cret-event"]`))
	r = r.WithContext(log.WithLogger(r.Context(), slog.New(slog.NewTextHandler(&logs, nil))))
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status %d: %s; want 400", w.Code, w.Body)
	}
	if strings.Contains(logs.String(), "s3cret-event") {
		t.Errorf("the log has the body: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "type=array") {
		t.Errorf("the log doesn't say the body is an array: %s", logs.String())
	}
}
