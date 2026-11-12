package graph

// The lookup a new input or link goes through before the draft is edited. It
// lives here rather than beside the resolvers that call it because gqlgen
// rewrites schema.resolvers.go from the schema and drops whatever it does not
// recognise as a resolver.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// meshAgentVersion finds the agent version an input, or one end of a link,
// points at: the version named, which has to be a version of the agent, or
// else the version the agent is on. role is "input", "from" or "to".
func (r *mutationResolver) meshAgentVersion(
	ctx context.Context,
	role string,
	agentID configuration.AgentID,
	versionID optional.Optional[configuration.AgentVersionID],
) (configuration.AgentVersionID, error) {
	if versionID.HasValue() {
		version, err := r.agentVersionQueries.GetAgentVersion(ctx, versionID.Value())
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("the %s agent version %s was not found", role, versionID.Value().ExternalRepresentation())
		}
		if err != nil {
			return 0, err
		}
		if version.AgentID != agentID {
			return 0, fmt.Errorf("the %s agent version %s is not a version of agent %s",
				role, version.ID.ExternalRepresentation(), agentID.ExternalRepresentation())
		}
		return version.ID, nil
	}

	version, err := r.agentVersionQueries.GetLatestAgentVersion(ctx, agentID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("the %s agent %s was not found", role, agentID.ExternalRepresentation())
	}
	if err != nil {
		return 0, err
	}
	return version.ID, nil
}
