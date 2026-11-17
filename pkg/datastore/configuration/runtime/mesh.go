package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/optional"
)

type MeshProvider struct {
	meshVersionQueries configuration.MeshVersionQueries
	routeProvider      *RouteProvider
	graphLoader        MeshVersionGraphLoader
	meshBuilder        *meshgraph.Builder

	// boundarySource resolves the boundaries of a conversation's mesh, and
	// decisions keeps the tool calls they refuse.
	boundarySource *BoundarySource
	decisions      boundary.DecisionRecorder
}

// meshProviderOptions are what a MeshProviderOption changes.
type meshProviderOptions struct {
	wrapToolExecutor func(externaltool.ToolExecutor) externaltool.ToolExecutor
	graphLoader      MeshVersionGraphLoader
}

// A MeshProviderOption changes how a MeshProvider builds its meshes.
type MeshProviderOption func(*meshProviderOptions)

// WithToolExecutorWrapper has each mesh call its tools through what wrap
// returns for the tool executor the mesh would use otherwise.
func WithToolExecutorWrapper(wrap func(externaltool.ToolExecutor) externaltool.ToolExecutor) MeshProviderOption {
	return func(o *meshProviderOptions) {
		o.wrapToolExecutor = wrap
	}
}

// WithMeshVersionGraphLoader has the provider read mesh versions with loader,
// in place of reading each table on its own.
func WithMeshVersionGraphLoader(loader MeshVersionGraphLoader) MeshProviderOption {
	return func(o *meshProviderOptions) {
		o.graphLoader = loader
	}
}

func NewMeshProvider(
	db *tx.DB,
	credentials credential.Service,
	mcpGateway *mcp.Gateway,
	checkpointer mesh.Checkpointer,
	dispatcher mesh.Dispatcher,
	eventHooks []eventhooks.EventHook,
	maxIterations int,
	maxToolFailures int,
	maxToolFailuresPerTool int,
	particleService *particle.Service,
	memoryProvider meshgraph.AgentMemoryProvider,
	decisions boundary.DecisionRecorder,
	blobs *blob.Store[configuration.BlobID],
	opts ...MeshProviderOption,
) *MeshProvider {
	var options meshProviderOptions
	for _, opt := range opts {
		opt(&options)
	}
	graphLoader := options.graphLoader
	if graphLoader == nil {
		graphLoader = NewMeshGraphLoader(db)
	}
	particleManifests := NewLocalParticleManifests(
		configuration.NewInstalledParticleQueries(db),
		configuration.NewParticleArtifactQueries(db),
	)
	return &MeshProvider{
		meshVersionQueries: configuration.NewMeshVersionQueries(db),
		routeProvider:      NewRouteProvider(db),
		graphLoader:        graphLoader,
		meshBuilder: meshgraph.NewBuilder(
			db,
			credentials,
			mcpGateway,
			particleService,
			particleManifests,
			memoryProvider,
			localSkillFileReader{configuration.NewSkillFileQueries(db), blobs},
			checkpointer,
			dispatcher,
			eventHooks,
			maxIterations,
			maxToolFailures,
			maxToolFailuresPerTool,
			options.wrapToolExecutor,
		),
		boundarySource: NewBoundarySource(db),
		decisions:      decisions,
	}
}

func (m *MeshProvider) GetMesh(ctx context.Context, meshIDStr optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeIDStr optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error) {
	resolvedVersion, err := m.referencedVersion(ctx, meshIDStr, meshOrdinal, meshVersionLabel, routeIDStr)
	if err != nil {
		return "", nil, "", err
	}
	m2, err := m.createMeshFromVersion(ctx, resolvedVersion, nil)
	if err != nil {
		return "", nil, "", err
	}
	return mesh.ID(resolvedVersion.MeshID.ExternalRepresentation()), m2, mesh.VersionID(resolvedVersion.ID.ExternalRepresentation()), nil
}

func (m *MeshProvider) ResolveMeshVersion(ctx context.Context, meshIDStr optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeIDStr optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	resolvedVersion, err := m.referencedVersion(ctx, meshIDStr, meshOrdinal, meshVersionLabel, routeIDStr)
	if err != nil {
		return "", "", err
	}
	return mesh.ID(resolvedVersion.MeshID.ExternalRepresentation()), mesh.VersionID(resolvedVersion.ID.ExternalRepresentation()), nil
}

// referencedVersion reads the mesh version a mesh ID with an ordinal, a label
// or neither (the draft), or a route names.
func (m *MeshProvider) referencedVersion(ctx context.Context, meshIDStr optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeIDStr optional.Optional[mesh.RouteID]) (*configuration.MeshVersion, error) {
	var resolvedVersion *configuration.MeshVersion
	if meshIDStr.HasValue() {
		meshID, err := common.ParseID[configuration.Mesh](string(meshIDStr.Value()))
		if err != nil {
			return nil, fmt.Errorf("invalid mesh_id %q: %w", meshIDStr.Value(), err)
		}
		if meshOrdinal.HasValue() {
			version, err := m.meshVersionQueries.GetMeshVersionByOrdinal(ctx, meshID, meshOrdinal.Value())
			if err != nil {
				return nil, err
			}

			resolvedVersion = version
		} else if meshVersionLabel.HasValue() {
			version, err := m.meshVersionQueries.GetMeshVersionByLabel(ctx, meshID, meshVersionLabel.Value())
			if err != nil {
				return nil, err
			}

			resolvedVersion = version
		} else {
			version, err := m.meshVersionQueries.GetDraftMeshVersion(ctx, meshID)
			if err != nil {
				return nil, err
			}
			resolvedVersion = version
		}
	} else if routeIDStr.HasValue() {
		routeID, err := common.ParseID[configuration.Route](string(routeIDStr.Value()))
		if err != nil {
			return nil, fmt.Errorf("invalid route_id %q: %w", routeIDStr.Value(), err)
		}

		version, err := m.routeProvider.GetRouteVersion(ctx, routeID)
		if err != nil {
			return nil, err
		}

		resolvedVersion = version
	} else {
		return nil, fmt.Errorf("invalid request, mesh_id or route_id are required.")
	}

	return resolvedVersion, nil
}

// GetMeshVersion builds a mesh version for queueing requests. Its agents run
// no steps and make no tool calls: those run on the mesh GetConversationMesh
// builds, with the conversation's boundaries.
func (m *MeshProvider) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*mesh.Mesh, error) {
	mv, err := m.meshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}
	return m.createMeshFromVersion(ctx, mv, nil)
}

// GetConversationMesh builds the mesh convo runs on, with the boundaries of
// its mesh and of the access point it was created through applied to what
// its agents are given and the tools they call.
func (m *MeshProvider) GetConversationMesh(ctx context.Context, convo *convruntime.Conversation) (*mesh.Mesh, error) {
	mv, err := m.meshVersion(ctx, convo.MeshVersionID)
	if err != nil {
		return nil, err
	}
	// The route is how a user called in, and only the actions a user calls
	// check it, so the steps that run here don't need it.
	boundaryMesh, _, _, boundaries, err := m.boundarySource.ResolveBoundaryTarget(ctx, string(convo.MeshVersionID), "", convo.AccessPointID, boundary.Caller{})
	if err != nil {
		return nil, err
	}
	scope := boundary.NewConversationScope(boundaries, boundaryMesh, convo.BoundaryConversation(), m.decisions)
	return m.createMeshFromVersion(ctx, mv, scope)
}

// meshVersion reads a mesh version, or mesh.ErrVersionNotFound.
func (m *MeshProvider) meshVersion(ctx context.Context, meshVersionIDStr mesh.VersionID) (*configuration.MeshVersion, error) {
	meshVersionID, err := common.ParseID[configuration.MeshVersion](string(meshVersionIDStr))
	if err != nil {
		return nil, fmt.Errorf("invalid mesh_version_id %q: %w", meshVersionIDStr, err)
	}
	mv, err := m.meshVersionQueries.GetMeshVersion(ctx, meshVersionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", mesh.ErrVersionNotFound, meshVersionIDStr)
	}
	return mv, err
}

// createMeshFromVersion builds meshVersion with scope applied to its agents
// and tool calls. A nil scope runs no step or call.
func (m *MeshProvider) createMeshFromVersion(ctx context.Context, meshVersion *configuration.MeshVersion, scope *boundary.ConversationScope) (*mesh.Mesh, error) {
	graph, err := m.graphLoader.LoadMeshVersionGraph(ctx, meshVersion)
	if err != nil {
		return nil, err
	}
	return m.meshBuilder.Build(graph, scope)
}
