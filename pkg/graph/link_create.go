package graph

// The lookups a new link goes through before it is written. They live here
// rather than beside the resolver that calls them because gqlgen rewrites
// schema.resolvers.go from the schema and drops whatever it does not recognise
// as a resolver.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// checkLinkMesh reports a mesh that has no draft version to add a link to.
//
// The insert would find no draft and write a NULL, and Postgres reports that
// as a row-level security failure rather than a missing mesh.
func (r *mutationResolver) checkLinkMesh(ctx context.Context, meshID configuration.MeshID) error {
	_, err := r.meshVersionQueries.GetDraftMeshVersion(ctx, meshID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("mesh %s was not found", meshID.ExternalRepresentation())
	}
	return err
}

// linkAgentVersion finds the agent version one end of a link points at: the
// version named, which has to be a version of the agent, or else the version
// the agent is on. end is "from" or "to".
//
// A missing agent is reported here for the same reason as in checkLinkMesh.
func (r *mutationResolver) linkAgentVersion(
	ctx context.Context,
	end string,
	agentID configuration.AgentID,
	versionID optional.Optional[configuration.AgentVersionID],
) (configuration.AgentVersionID, error) {
	if versionID.HasValue() {
		version, err := r.agentVersionQueries.GetAgentVersion(ctx, versionID.Value())
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("the %s agent version %s was not found", end, versionID.Value().ExternalRepresentation())
		}
		if err != nil {
			return 0, err
		}
		if version.AgentID != agentID {
			return 0, fmt.Errorf("the %s agent version %s is not a version of agent %s",
				end, version.ID.ExternalRepresentation(), agentID.ExternalRepresentation())
		}
		return version.ID, nil
	}

	version, err := r.agentVersionQueries.GetLatestAgentVersion(ctx, agentID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("the %s agent %s was not found", end, agentID.ExternalRepresentation())
	}
	if err != nil {
		return 0, err
	}
	return version.ID, nil
}
