package graph

// The checks a new mesh goes through before it is written. They live here
// rather than beside the resolver that calls them because gqlgen rewrites
// schema.resolvers.go from the schema and drops whatever it does not recognise
// as a resolver.

import (
	"fmt"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// checkNewMesh reads the whole of a new mesh and reports the first thing wrong
// with it: a name two agents share, an end of a link that names no agent or
// names two, or a name that no agent of the mesh holds.
//
// An agent named by identity is not checked here. It belongs to the workspace
// rather than to this mesh, and the write that names it says whether it is
// there.
func checkNewMesh(input model.NewMesh) error {
	named := make(map[string]bool, len(input.Agents.Value()))
	for _, held := range input.Agents.Value() {
		if named[held.Name] {
			return fmt.Errorf("two agents of this mesh are named %q", held.Name)
		}
		named[held.Name] = true
	}

	for _, held := range input.Inputs.Value() {
		if err := checkMeshAgentRef(named, held.AgentID, held.AgentName, "input "+held.Name); err != nil {
			return err
		}
	}
	for _, held := range input.Links.Value() {
		if err := checkMeshAgentRef(named, held.FromAgentID, held.FromAgentName, "link "+held.Name); err != nil {
			return err
		}
		if err := checkMeshAgentRef(named, held.ToAgentID, held.ToAgentName, "link "+held.Name); err != nil {
			return err
		}
	}
	return nil
}

// checkMeshAgentRef reports whether one end of an input or a link names one
// agent of the mesh.
func checkMeshAgentRef(
	named map[string]bool,
	id graphql.Omittable[*common.EntityID[configuration.Agent]],
	name graphql.Omittable[*string],
	where string,
) error {
	byID := id.IsSet() && id.Value() != nil
	byName := name.IsSet() && name.Value() != nil && *name.Value() != ""
	switch {
	case byID && byName:
		return fmt.Errorf("the %s names an agent by identity and by name, and takes one of them", where)
	case !byID && !byName:
		return fmt.Errorf("the %s names no agent", where)
	case byName && !named[*name.Value()]:
		return fmt.Errorf("the %s names the agent %q, which this mesh does not create",
			where, *name.Value())
	}
	return nil
}

// A meshAgent is an agent an input or a link of a new mesh names. The version
// is zero for an agent that was named by identity rather than created here.
type meshAgent struct {
	id      common.EntityID[configuration.Agent]
	version common.EntityID[configuration.AgentVersion]
}

// versionID is the version the agent was created at, or unset for an agent
// named by identity, which takes the version it is on.
func (agent meshAgent) versionID() optional.Optional[configuration.AgentVersionID] {
	if agent.version == 0 {
		return optional.Uninitialized[configuration.AgentVersionID]()
	}
	return optional.Of(agent.version)
}

// meshAgentOf is the agent one end of an input or a link names, by identity or
// by the name of an agent created with the mesh.
func meshAgentOf(
	agents map[string]meshAgent,
	id graphql.Omittable[*common.EntityID[configuration.Agent]],
	name graphql.Omittable[*string],
	where string,
) (meshAgent, error) {
	if id.IsSet() && id.Value() != nil {
		return meshAgent{id: *id.Value()}, nil
	}
	if name.IsSet() && name.Value() != nil {
		if held, ok := agents[*name.Value()]; ok {
			return held, nil
		}
	}
	return meshAgent{}, fmt.Errorf("the %s names no agent of this mesh", where)
}
