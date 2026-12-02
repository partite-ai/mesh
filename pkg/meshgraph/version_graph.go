package meshgraph

import (
	"fmt"
	"slices"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A VersionGraph is the inputs and links a mesh version is written with. A
// version is written whole and never changed, so the graph is checked as a
// whole before it is written.
type VersionGraph struct {
	Inputs []VersionInput
	Links  []VersionLink
}

// A VersionInput is where a request enters a mesh version: the agent version
// it starts at, and what the mesh can answer with.
type VersionInput struct {
	Name           string
	AgentVersionID configuration.AgentVersionID
	Responses      []VersionResponse
}

// A VersionLink is what one agent version of a mesh version can send another.
// A link that keeps control needs at least one response.
type VersionLink struct {
	FromAgentVersionID configuration.AgentVersionID
	ToAgentVersionID   configuration.AgentVersionID
	Name               string
	Description        optional.Optional[string]
	TransfersControl   bool
	Responses          []VersionResponse
}

// A VersionResponse is a response of an input or a link.
type VersionResponse struct {
	Name        string
	Description string
	MessageType *serializable.TMap
}

// NewVersionGraph is the graph of a stored mesh version, from its inputs, its
// links and their responses.
func NewVersionGraph(
	inputs []*configuration.Input,
	inputResponses []*configuration.InputResponse,
	links []*configuration.Link,
	linkResponses []*configuration.LinkResponse,
) *VersionGraph {
	graph := &VersionGraph{
		Inputs: make([]VersionInput, 0, len(inputs)),
		Links:  make([]VersionLink, 0, len(links)),
	}
	responsesOfInput := make(map[configuration.InputID][]VersionResponse, len(inputs))
	for _, response := range inputResponses {
		responsesOfInput[response.InputID] = append(responsesOfInput[response.InputID], VersionResponse{
			Name: response.Name, Description: response.Description, MessageType: response.MessageType,
		})
	}
	for _, input := range inputs {
		graph.Inputs = append(graph.Inputs, VersionInput{
			Name:           input.Name,
			AgentVersionID: input.AgentVersionID,
			Responses:      responsesOfInput[input.ID],
		})
	}
	responsesOfLink := make(map[configuration.LinkID][]VersionResponse, len(links))
	for _, response := range linkResponses {
		responsesOfLink[response.LinkID] = append(responsesOfLink[response.LinkID], VersionResponse{
			Name: response.Name, Description: response.Description, MessageType: response.MessageType,
		})
	}
	for _, link := range links {
		graph.Links = append(graph.Links, VersionLink{
			FromAgentVersionID: link.FromAgentVersionID,
			ToAgentVersionID:   link.ToAgentVersionID,
			Name:               link.Name,
			Description:        link.Description,
			TransfersControl:   link.TransfersControl,
			Responses:          responsesOfLink[link.ID],
		})
	}
	return graph
}

// AgentVersionIDs are the agent versions the graph's inputs and links use.
func (g *VersionGraph) AgentVersionIDs() []configuration.AgentVersionID {
	var ids []configuration.AgentVersionID
	for _, input := range g.Inputs {
		ids = append(ids, input.AgentVersionID)
	}
	for _, link := range g.Links {
		ids = append(ids, link.FromAgentVersionID, link.ToAgentVersionID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// ReplaceAgentVersion puts agent version replacement in place of agent
// version old at every input and every end of a link. It refuses a
// replacement that leaves two links between the same agent versions.
func (g *VersionGraph) ReplaceAgentVersion(old, replacement configuration.AgentVersionID) error {
	for i := range g.Inputs {
		if g.Inputs[i].AgentVersionID == old {
			g.Inputs[i].AgentVersionID = replacement
		}
	}
	for i := range g.Links {
		if g.Links[i].FromAgentVersionID == old {
			g.Links[i].FromAgentVersionID = replacement
		}
		if g.Links[i].ToAgentVersionID == old {
			g.Links[i].ToAgentVersionID = replacement
		}
	}
	if from, to, ok := g.repeatedLinkEnds(); ok {
		return conflictError("putting agent version %s in place of %s would give the mesh two links from %s to %s",
			replacement.ExternalRepresentation(), old.ExternalRepresentation(),
			from.ExternalRepresentation(), to.ExternalRepresentation())
	}
	return nil
}

// Check reports the first thing wrong with the graph: two inputs with one
// name, two links between the same agent versions, two responses of one input
// or link with one name, a link that starts where no input reaches, or a link
// that keeps control and has no response.
func (g *VersionGraph) Check() error {
	inputNames := make(map[string]bool, len(g.Inputs))
	for _, input := range g.Inputs {
		if inputNames[input.Name] {
			return conflictError("the mesh has two inputs named %q", input.Name)
		}
		inputNames[input.Name] = true
		if err := checkResponseNames(input.Responses, fmt.Sprintf("input %q", input.Name)); err != nil {
			return err
		}
	}
	if from, to, ok := g.repeatedLinkEnds(); ok {
		return conflictError("the mesh has two links from agent version %s to %s",
			from.ExternalRepresentation(), to.ExternalRepresentation())
	}
	reached := g.reachedAgentVersions()
	for _, link := range g.Links {
		if err := checkResponseNames(link.Responses, fmt.Sprintf("link %q", link.Name)); err != nil {
			return err
		}
		if !reached[link.FromAgentVersionID] {
			return validationError("link %q starts at agent version %s, which no input of the mesh reaches",
				link.Name, link.FromAgentVersionID.ExternalRepresentation())
		}
		if !link.TransfersControl && len(link.Responses) == 0 {
			return validationError("link %q keeps control, so it needs at least one response", link.Name)
		}
	}
	return nil
}

// repeatedLinkEnds are the ends of the first link that runs between the same
// agent versions as a link before it.
func (g *VersionGraph) repeatedLinkEnds() (from, to configuration.AgentVersionID, ok bool) {
	type linkEnds struct{ from, to configuration.AgentVersionID }
	seen := make(map[linkEnds]bool, len(g.Links))
	for _, link := range g.Links {
		ends := linkEnds{link.FromAgentVersionID, link.ToAgentVersionID}
		if seen[ends] {
			return ends.from, ends.to, true
		}
		seen[ends] = true
	}
	return 0, 0, false
}

// reachedAgentVersions are the agent versions an input enters at, and those
// the links reach from them.
func (g *VersionGraph) reachedAgentVersions() map[configuration.AgentVersionID]bool {
	linksFrom := make(map[configuration.AgentVersionID][]VersionLink, len(g.Links))
	for _, link := range g.Links {
		linksFrom[link.FromAgentVersionID] = append(linksFrom[link.FromAgentVersionID], link)
	}
	reached := make(map[configuration.AgentVersionID]bool, len(g.Inputs)+len(g.Links))
	var toFollow []configuration.AgentVersionID
	for _, input := range g.Inputs {
		if !reached[input.AgentVersionID] {
			reached[input.AgentVersionID] = true
			toFollow = append(toFollow, input.AgentVersionID)
		}
	}
	for len(toFollow) > 0 {
		from := toFollow[len(toFollow)-1]
		toFollow = toFollow[:len(toFollow)-1]
		for _, link := range linksFrom[from] {
			if !reached[link.ToAgentVersionID] {
				reached[link.ToAgentVersionID] = true
				toFollow = append(toFollow, link.ToAgentVersionID)
			}
		}
	}
	return reached
}

func checkResponseNames(responses []VersionResponse, owner string) error {
	names := make(map[string]bool, len(responses))
	for _, response := range responses {
		if names[response.Name] {
			return conflictError("%s has two responses named %q", owner, response.Name)
		}
		names[response.Name] = true
	}
	return nil
}

func validationError(format string, args ...any) error {
	return errors.WithErrorCategory(fmt.Errorf(format, args...), errors.ErrorCategoryValidation)
}

func conflictError(format string, args ...any) error {
	return errors.WithErrorCategory(fmt.Errorf(format, args...), errors.ErrorCategoryConflict)
}
