package meshgraph

import (
	"fmt"
	"slices"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A DraftEditor works out what to write to a mesh draft for a series of
// edits to its inputs, its links and their responses. It starts from the
// draft as stored. Each edit reports what is wrong with it alone, and Plan
// reports what is wrong with the edits together, or says what to write.
//
// A link is reachable when it starts at an agent version that an input enters
// at, or that a reachable link ends at. Plan drops the links that are not:
// those the edits left behind, and those the draft already held. A link the
// edits added, or whose start they moved, has to be reachable.
type DraftEditor struct {
	storedInputs map[configuration.InputID]*draftInput
	storedLinks  map[configuration.LinkID]*draftLink
	inputs       []*draftInput
	links        []*draftLink
}

// A DraftResponse is a response of an input or a link, as a draft edit gives it.
type DraftResponse struct {
	Name        string
	Description string
	MessageType *serializable.TMap
}

// ResponseChanges are the changes to one response. A field left unset is
// kept.
type ResponseChanges struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
	MessageType optional.Optional[*serializable.TMap]
}

// A DraftInput is an input of a mesh draft.
type DraftInput struct {
	Name           string
	AgentVersionID configuration.AgentVersionID
	Responses      []DraftResponse
}

// InputChanges are the changes to one input. A field left unset is kept, and
// Responses replaces every response the input has.
type InputChanges struct {
	Name           optional.Optional[string]
	AgentVersionID optional.Optional[configuration.AgentVersionID]
	Responses      optional.Optional[[]DraftResponse]
}

// A DraftLink is a link of a mesh draft. A link that keeps control needs at
// least one response.
type DraftLink struct {
	FromAgentVersionID configuration.AgentVersionID
	ToAgentVersionID   configuration.AgentVersionID
	Name               string
	Description        optional.Optional[string]
	TransfersControl   bool
	Responses          []DraftResponse
}

// LinkChanges are the changes to one link. A field left unset is kept, a
// Description set to nil clears it, and Responses replaces every response the
// link has.
type LinkChanges struct {
	FromAgentVersionID optional.Optional[configuration.AgentVersionID]
	ToAgentVersionID   optional.Optional[configuration.AgentVersionID]
	Name               optional.Optional[string]
	Description        optional.Optional[string]
	TransfersControl   optional.Optional[bool]
	Responses          optional.Optional[[]DraftResponse]
}

// A DraftEditPlan is what to write for a series of edits. Writing the removals,
// then the changes, then the new inputs and links, in the order listed, never
// leaves two inputs with one name or two links with the same ends. Deleting an
// input or a link deletes its responses.
type DraftEditPlan struct {
	RemovedLinks  []configuration.LinkID
	RemovedInputs []configuration.InputID
	ChangedInputs []*DraftInputChange
	ChangedLinks  []*DraftLinkChange
	NewInputs     []*DraftInput
	NewLinks      []*DraftLink
}

// A DraftInputChange is what to write to one stored input. Its responses are
// removed, then changed, then added.
type DraftInputChange struct {
	ID               configuration.InputID
	Params           *configuration.InputUpdateParams
	RemovedResponses []configuration.InputResponseID
	ChangedResponses map[configuration.InputResponseID]*configuration.InputResponseUpdateParams
	NewResponses     []*configuration.InputResponseCreateParams
}

// A DraftLinkChange is what to write to one stored link. Its responses are
// removed, then changed, then added.
type DraftLinkChange struct {
	ID               configuration.LinkID
	Params           *configuration.LinkUpdateParams
	RemovedResponses []configuration.LinkResponseID
	ChangedResponses map[configuration.LinkResponseID]*configuration.LinkResponseUpdateParams
	NewResponses     []*configuration.LinkResponseCreateParams
}

// A draftResponse is a response as edited. Its ID is zero when the edits
// added it.
type draftResponse[ID comparable] struct {
	id ID
	DraftResponse
}

type draftInput struct {
	id             configuration.InputID
	name           string
	agentVersionID configuration.AgentVersionID
	responses      []draftResponse[configuration.InputResponseID]
}

type draftLink struct {
	id                 configuration.LinkID
	fromAgentVersionID configuration.AgentVersionID
	toAgentVersionID   configuration.AgentVersionID
	name               string
	description        optional.Optional[string]
	transfersControl   bool
	responses          []draftResponse[configuration.LinkResponseID]
	// startEdited is true when the edits added the link or moved its start.
	startEdited bool
	// responsesEdited is true when the edits added the link, or changed
	// whether it transfers control or what it can send back.
	responsesEdited bool
}

// NewDraftEditor starts editing a mesh draft from its stored inputs, links and
// their responses.
func NewDraftEditor(
	inputs []*configuration.Input,
	inputResponses []*configuration.InputResponse,
	links []*configuration.Link,
	linkResponses []*configuration.LinkResponse,
) *DraftEditor {
	e := &DraftEditor{
		storedInputs: make(map[configuration.InputID]*draftInput, len(inputs)),
		storedLinks:  make(map[configuration.LinkID]*draftLink, len(links)),
	}
	for _, input := range inputs {
		stored := &draftInput{id: input.ID, name: input.Name, agentVersionID: input.AgentVersionID}
		e.storedInputs[input.ID] = stored
		e.inputs = append(e.inputs, stored)
	}
	for _, response := range inputResponses {
		if input, ok := e.storedInputs[response.InputID]; ok {
			input.responses = append(input.responses, draftResponse[configuration.InputResponseID]{
				id:            response.ID,
				DraftResponse: DraftResponse{Name: response.Name, Description: response.Description, MessageType: response.MessageType},
			})
		}
	}
	for _, link := range links {
		stored := &draftLink{
			id:                 link.ID,
			fromAgentVersionID: link.FromAgentVersionID,
			toAgentVersionID:   link.ToAgentVersionID,
			name:               link.Name,
			description:        link.Description,
			transfersControl:   link.TransfersControl,
		}
		e.storedLinks[link.ID] = stored
		e.links = append(e.links, stored)
	}
	for _, response := range linkResponses {
		if link, ok := e.storedLinks[response.LinkID]; ok {
			link.responses = append(link.responses, draftResponse[configuration.LinkResponseID]{
				id:            response.ID,
				DraftResponse: DraftResponse{Name: response.Name, Description: response.Description, MessageType: response.MessageType},
			})
		}
	}
	// The stored values stay as they were loaded, for Plan to compare with,
	// so each edit works on copies.
	for i, input := range e.inputs {
		edited := *input
		edited.responses = slices.Clone(input.responses)
		e.inputs[i] = &edited
	}
	for i, link := range e.links {
		edited := *link
		edited.responses = slices.Clone(link.responses)
		e.links[i] = &edited
	}
	return e
}

// AgentVersionIDs are the agent versions the draft's inputs and links use, as
// edited so far.
func (e *DraftEditor) AgentVersionIDs() []configuration.AgentVersionID {
	var ids []configuration.AgentVersionID
	for _, input := range e.inputs {
		ids = append(ids, input.agentVersionID)
	}
	for _, link := range e.links {
		ids = append(ids, link.fromAgentVersionID, link.toAgentVersionID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// AddCopyOf adds the inputs and links another mesh version holds, with their
// responses. Like links this draft already held, a link that no input of the
// copy reaches is dropped.
func (e *DraftEditor) AddCopyOf(
	inputs []*configuration.Input,
	inputResponses []*configuration.InputResponse,
	links []*configuration.Link,
	linkResponses []*configuration.LinkResponse,
) error {
	copied := NewDraftEditor(inputs, inputResponses, links, linkResponses)
	for _, input := range copied.inputs {
		if e.findInput(input.name) != nil {
			return conflictError("the mesh already has an input named %q", input.name)
		}
		input.id = 0
		input.responses = newCopyOfResponses(input.responses)
		e.inputs = append(e.inputs, input)
	}
	for _, link := range copied.links {
		if e.findLink(link.fromAgentVersionID, link.toAgentVersionID) != nil {
			return duplicateLinkError(link.fromAgentVersionID, link.toAgentVersionID)
		}
		link.id = 0
		link.responses = newCopyOfResponses(link.responses)
		e.links = append(e.links, link)
	}
	return nil
}

// AddInput adds an input.
func (e *DraftEditor) AddInput(input DraftInput) error {
	if e.findInput(input.Name) != nil {
		return conflictError("the mesh already has an input named %q", input.Name)
	}
	responses, err := newDraftResponses[configuration.InputResponseID](input.Responses, fmt.Sprintf("input %q", input.Name))
	if err != nil {
		return err
	}
	e.inputs = append(e.inputs, &draftInput{name: input.Name, agentVersionID: input.AgentVersionID, responses: responses})
	return nil
}

// UpdateInput changes the input with this name.
func (e *DraftEditor) UpdateInput(name string, changes InputChanges) error {
	input := e.findInput(name)
	if input == nil {
		return missingInputError(name)
	}
	if changes.Name.IsSet() {
		if !changes.Name.HasValue() {
			return validationError("the name of input %q can't be cleared", name)
		}
		if newName := changes.Name.Value(); newName != name && e.findInput(newName) != nil {
			return conflictError("the mesh already has an input named %q", newName)
		}
	}
	if changes.AgentVersionID.IsSet() && !changes.AgentVersionID.HasValue() {
		return validationError("the agent version of input %q can't be cleared", name)
	}
	if changes.Responses.IsSet() {
		responses, err := newDraftResponses[configuration.InputResponseID](changes.Responses.Value(), fmt.Sprintf("input %q", name))
		if err != nil {
			return err
		}
		input.responses = responses
	}
	if changes.Name.IsSet() {
		input.name = changes.Name.Value()
	}
	if changes.AgentVersionID.IsSet() {
		input.agentVersionID = changes.AgentVersionID.Value()
	}
	return nil
}

// RemoveInput removes the input with this name. It returns the input's stored
// ID, which is zero for an input these edits added.
func (e *DraftEditor) RemoveInput(name string) (configuration.InputID, error) {
	i := slices.IndexFunc(e.inputs, func(input *draftInput) bool { return input.name == name })
	if i < 0 {
		return 0, missingInputError(name)
	}
	id := e.inputs[i].id
	e.inputs = slices.Delete(e.inputs, i, i+1)
	return id, nil
}

// AddInputResponse adds a response to the input with this name.
func (e *DraftEditor) AddInputResponse(inputName string, response DraftResponse) error {
	input := e.findInput(inputName)
	if input == nil {
		return missingInputError(inputName)
	}
	responses, err := addDraftResponse(input.responses, response, fmt.Sprintf("input %q", inputName))
	if err != nil {
		return err
	}
	input.responses = responses
	return nil
}

// UpdateInputResponse changes a response of the input with this name.
func (e *DraftEditor) UpdateInputResponse(inputName, responseName string, changes ResponseChanges) error {
	input := e.findInput(inputName)
	if input == nil {
		return missingInputError(inputName)
	}
	return updateDraftResponse(input.responses, responseName, changes, fmt.Sprintf("input %q", inputName))
}

// RemoveInputResponse removes a response of the input with this name.
func (e *DraftEditor) RemoveInputResponse(inputName, responseName string) error {
	input := e.findInput(inputName)
	if input == nil {
		return missingInputError(inputName)
	}
	responses, err := removeDraftResponse(input.responses, responseName, fmt.Sprintf("input %q", inputName))
	if err != nil {
		return err
	}
	input.responses = responses
	return nil
}

// AddLink adds a link.
func (e *DraftEditor) AddLink(link DraftLink) error {
	if e.findLink(link.FromAgentVersionID, link.ToAgentVersionID) != nil {
		return duplicateLinkError(link.FromAgentVersionID, link.ToAgentVersionID)
	}
	responses, err := newDraftResponses[configuration.LinkResponseID](link.Responses, fmt.Sprintf("link %q", link.Name))
	if err != nil {
		return err
	}
	e.links = append(e.links, &draftLink{
		fromAgentVersionID: link.FromAgentVersionID,
		toAgentVersionID:   link.ToAgentVersionID,
		name:               link.Name,
		description:        link.Description,
		transfersControl:   link.TransfersControl,
		responses:          responses,
		startEdited:        true,
		responsesEdited:    true,
	})
	return nil
}

// UpdateLink changes the link between these agent versions.
func (e *DraftEditor) UpdateLink(from, to configuration.AgentVersionID, changes LinkChanges) error {
	link := e.findLink(from, to)
	if link == nil {
		return missingLinkError(from, to)
	}
	switch {
	case changes.Name.IsSet() && !changes.Name.HasValue():
		return validationError("the name of link %q can't be cleared", link.name)
	case changes.FromAgentVersionID.IsSet() && !changes.FromAgentVersionID.HasValue():
		return validationError("the start of link %q can't be cleared", link.name)
	case changes.ToAgentVersionID.IsSet() && !changes.ToAgentVersionID.HasValue():
		return validationError("the end of link %q can't be cleared", link.name)
	case changes.TransfersControl.IsSet() && !changes.TransfersControl.HasValue():
		return validationError("whether link %q transfers control can't be cleared", link.name)
	}
	newFrom, newTo := from, to
	if changes.FromAgentVersionID.IsSet() {
		newFrom = changes.FromAgentVersionID.Value()
	}
	if changes.ToAgentVersionID.IsSet() {
		newTo = changes.ToAgentVersionID.Value()
	}
	if (newFrom != from || newTo != to) && e.findLink(newFrom, newTo) != nil {
		return duplicateLinkError(newFrom, newTo)
	}
	if changes.Responses.IsSet() {
		responses, err := newDraftResponses[configuration.LinkResponseID](changes.Responses.Value(), fmt.Sprintf("link %q", link.name))
		if err != nil {
			return err
		}
		link.responses = responses
		link.responsesEdited = true
	}
	if newFrom != from {
		link.fromAgentVersionID = newFrom
		link.startEdited = true
	}
	link.toAgentVersionID = newTo
	if changes.Name.IsSet() {
		link.name = changes.Name.Value()
	}
	if changes.Description.IsSet() {
		link.description = changes.Description
	}
	if changes.TransfersControl.IsSet() && changes.TransfersControl.Value() != link.transfersControl {
		link.transfersControl = changes.TransfersControl.Value()
		link.responsesEdited = true
	}
	return nil
}

// RemoveLink removes the link between these agent versions. It returns the
// link's stored ID, which is zero for a link these edits added.
func (e *DraftEditor) RemoveLink(from, to configuration.AgentVersionID) (configuration.LinkID, error) {
	i := slices.IndexFunc(e.links, func(link *draftLink) bool {
		return link.fromAgentVersionID == from && link.toAgentVersionID == to
	})
	if i < 0 {
		return 0, missingLinkError(from, to)
	}
	id := e.links[i].id
	e.links = slices.Delete(e.links, i, i+1)
	return id, nil
}

// AddLinkResponse adds a response to the link between these agent versions.
func (e *DraftEditor) AddLinkResponse(from, to configuration.AgentVersionID, response DraftResponse) error {
	link := e.findLink(from, to)
	if link == nil {
		return missingLinkError(from, to)
	}
	responses, err := addDraftResponse(link.responses, response, fmt.Sprintf("link %q", link.name))
	if err != nil {
		return err
	}
	link.responses = responses
	link.responsesEdited = true
	return nil
}

// UpdateLinkResponse changes a response of the link between these agent
// versions.
func (e *DraftEditor) UpdateLinkResponse(from, to configuration.AgentVersionID, responseName string, changes ResponseChanges) error {
	link := e.findLink(from, to)
	if link == nil {
		return missingLinkError(from, to)
	}
	return updateDraftResponse(link.responses, responseName, changes, fmt.Sprintf("link %q", link.name))
}

// RemoveLinkResponse removes a response of the link between these agent
// versions.
func (e *DraftEditor) RemoveLinkResponse(from, to configuration.AgentVersionID, responseName string) error {
	link := e.findLink(from, to)
	if link == nil {
		return missingLinkError(from, to)
	}
	responses, err := removeDraftResponse(link.responses, responseName, fmt.Sprintf("link %q", link.name))
	if err != nil {
		return err
	}
	link.responses = responses
	link.responsesEdited = true
	return nil
}

// ReplaceAgentVersion moves every input and link end at agent version old to
// agent version replacement.
func (e *DraftEditor) ReplaceAgentVersion(old, replacement configuration.AgentVersionID) error {
	if !slices.Contains(e.AgentVersionIDs(), old) {
		return errors.WithErrorCategory(fmt.Errorf("the mesh does not use agent version %s", old.ExternalRepresentation()), errors.ErrorCategoryNotFound)
	}
	if old == replacement {
		return nil
	}
	for _, input := range e.inputs {
		if input.agentVersionID == old {
			input.agentVersionID = replacement
		}
	}
	for _, link := range e.links {
		if link.fromAgentVersionID == old {
			link.fromAgentVersionID = replacement
		}
		if link.toAgentVersionID == old {
			link.toAgentVersionID = replacement
		}
	}
	type linkEnds struct{ from, to configuration.AgentVersionID }
	seen := make(map[linkEnds]bool, len(e.links))
	for _, link := range e.links {
		ends := linkEnds{link.fromAgentVersionID, link.toAgentVersionID}
		if seen[ends] {
			return conflictError("putting agent version %s in place of %s would give the mesh two links from %s to %s",
				replacement.ExternalRepresentation(), old.ExternalRepresentation(),
				ends.from.ExternalRepresentation(), ends.to.ExternalRepresentation())
		}
		seen[ends] = true
	}
	return nil
}

// Plan says what to write for the edits, or why they can't be made.
func (e *DraftEditor) Plan() (*DraftEditPlan, error) {
	reached := e.reachedAgentVersions()
	plan := &DraftEditPlan{}
	var kept []*draftLink
	for _, link := range e.links {
		if reached[link.fromAgentVersionID] {
			kept = append(kept, link)
			continue
		}
		if link.startEdited {
			return nil, validationError("link %q starts at agent version %s, which no input of the mesh reaches",
				link.name, link.fromAgentVersionID.ExternalRepresentation())
		}
		// The edits left the link behind, or the draft held it so.
		if link.id != 0 {
			plan.RemovedLinks = append(plan.RemovedLinks, link.id)
		}
	}
	for _, link := range kept {
		if link.responsesEdited && !link.transfersControl && len(link.responses) == 0 {
			return nil, validationError("link %q keeps control, so it needs at least one response", link.name)
		}
	}

	keptLinks := make(map[configuration.LinkID]bool, len(kept))
	for _, link := range kept {
		keptLinks[link.id] = true
		if link.id == 0 {
			plan.NewLinks = append(plan.NewLinks, link.newDraftLink())
		} else if change := link.changeFrom(e.storedLinks[link.id]); change != nil {
			plan.ChangedLinks = append(plan.ChangedLinks, change)
		}
	}
	for id := range e.storedLinks {
		if !keptLinks[id] && !slices.Contains(plan.RemovedLinks, id) {
			plan.RemovedLinks = append(plan.RemovedLinks, id)
		}
	}

	keptInputs := make(map[configuration.InputID]bool, len(e.inputs))
	for _, input := range e.inputs {
		keptInputs[input.id] = true
		if input.id == 0 {
			plan.NewInputs = append(plan.NewInputs, input.newDraftInput())
		} else if change := input.changeFrom(e.storedInputs[input.id]); change != nil {
			plan.ChangedInputs = append(plan.ChangedInputs, change)
		}
	}
	for id := range e.storedInputs {
		if !keptInputs[id] {
			plan.RemovedInputs = append(plan.RemovedInputs, id)
		}
	}
	slices.Sort(plan.RemovedLinks)
	slices.Sort(plan.RemovedInputs)
	return plan, nil
}

// reachedAgentVersions are the agent versions an input enters at, and those
// the links reach from them.
func (e *DraftEditor) reachedAgentVersions() map[configuration.AgentVersionID]bool {
	linksFrom := make(map[configuration.AgentVersionID][]*draftLink, len(e.links))
	for _, link := range e.links {
		linksFrom[link.fromAgentVersionID] = append(linksFrom[link.fromAgentVersionID], link)
	}
	reached := make(map[configuration.AgentVersionID]bool, len(e.inputs)+len(e.links))
	var toFollow []configuration.AgentVersionID
	for _, input := range e.inputs {
		if !reached[input.agentVersionID] {
			reached[input.agentVersionID] = true
			toFollow = append(toFollow, input.agentVersionID)
		}
	}
	for len(toFollow) > 0 {
		from := toFollow[len(toFollow)-1]
		toFollow = toFollow[:len(toFollow)-1]
		for _, link := range linksFrom[from] {
			if !reached[link.toAgentVersionID] {
				reached[link.toAgentVersionID] = true
				toFollow = append(toFollow, link.toAgentVersionID)
			}
		}
	}
	return reached
}

func (e *DraftEditor) findInput(name string) *draftInput {
	for _, input := range e.inputs {
		if input.name == name {
			return input
		}
	}
	return nil
}

func (e *DraftEditor) findLink(from, to configuration.AgentVersionID) *draftLink {
	for _, link := range e.links {
		if link.fromAgentVersionID == from && link.toAgentVersionID == to {
			return link
		}
	}
	return nil
}

func (input *draftInput) newDraftInput() *DraftInput {
	return &DraftInput{Name: input.name, AgentVersionID: input.agentVersionID, Responses: responsesOf(input.responses)}
}

// changeFrom is what to write to stored to make it input, or nil if nothing
// changed.
func (input *draftInput) changeFrom(stored *draftInput) *DraftInputChange {
	change := &DraftInputChange{ID: input.id, Params: &configuration.InputUpdateParams{}}
	changed := false
	if input.name != stored.name {
		change.Params.NewInputName = optional.Of(input.name)
		changed = true
	}
	if input.agentVersionID != stored.agentVersionID {
		change.Params.NewAgentVersionID = optional.Of(input.agentVersionID)
		changed = true
	}
	removed, updated, added := diffResponses(stored.responses, input.responses)
	change.RemovedResponses = removed
	for id, params := range updated {
		if change.ChangedResponses == nil {
			change.ChangedResponses = map[configuration.InputResponseID]*configuration.InputResponseUpdateParams{}
		}
		change.ChangedResponses[id] = (*configuration.InputResponseUpdateParams)(params)
	}
	for _, response := range added {
		change.NewResponses = append(change.NewResponses, &configuration.InputResponseCreateParams{
			Name: response.Name, Description: response.Description, MessageType: response.MessageType,
		})
	}
	if !changed && len(removed) == 0 && len(updated) == 0 && len(added) == 0 {
		return nil
	}
	return change
}

func (link *draftLink) newDraftLink() *DraftLink {
	return &DraftLink{
		FromAgentVersionID: link.fromAgentVersionID,
		ToAgentVersionID:   link.toAgentVersionID,
		Name:               link.name,
		Description:        link.description,
		TransfersControl:   link.transfersControl,
		Responses:          responsesOf(link.responses),
	}
}

// changeFrom is what to write to stored to make it link, or nil if nothing
// changed.
func (link *draftLink) changeFrom(stored *draftLink) *DraftLinkChange {
	change := &DraftLinkChange{ID: link.id, Params: &configuration.LinkUpdateParams{}}
	changed := false
	if link.fromAgentVersionID != stored.fromAgentVersionID {
		change.Params.NewFromAgentVersionID = optional.Of(link.fromAgentVersionID)
		changed = true
	}
	if link.toAgentVersionID != stored.toAgentVersionID {
		change.Params.NewToAgentVersionID = optional.Of(link.toAgentVersionID)
		changed = true
	}
	if link.name != stored.name {
		change.Params.Name = optional.Of(link.name)
		changed = true
	}
	if link.description.HasValue() != stored.description.HasValue() || link.description.Value() != stored.description.Value() {
		change.Params.Description = optional.Nil[string]()
		if link.description.HasValue() {
			change.Params.Description = optional.Of(link.description.Value())
		}
		changed = true
	}
	if link.transfersControl != stored.transfersControl {
		change.Params.TransfersControl = optional.Of(link.transfersControl)
		changed = true
	}
	removed, updated, added := diffResponses(stored.responses, link.responses)
	change.RemovedResponses = removed
	for id, params := range updated {
		if change.ChangedResponses == nil {
			change.ChangedResponses = map[configuration.LinkResponseID]*configuration.LinkResponseUpdateParams{}
		}
		change.ChangedResponses[id] = (*configuration.LinkResponseUpdateParams)(params)
	}
	for _, response := range added {
		change.NewResponses = append(change.NewResponses, &configuration.LinkResponseCreateParams{
			Name: response.Name, Description: response.Description, MessageType: response.MessageType,
		})
	}
	if !changed && len(removed) == 0 && len(updated) == 0 && len(added) == 0 {
		return nil
	}
	return change
}

// responseUpdateParams are the changes to a stored response, in the shape
// both kinds of response take.
type responseUpdateParams struct {
	Name        optional.Optional[string]
	Description optional.Optional[string]
	MessageType optional.Optional[*serializable.TMap]
}

// diffResponses compares the responses as stored with the responses as
// edited.
func diffResponses[ID comparable](stored, edited []draftResponse[ID]) (removed []ID, updated map[ID]*responseUpdateParams, added []DraftResponse) {
	editedByID := make(map[ID]draftResponse[ID], len(edited))
	var zero ID
	for _, response := range edited {
		if response.id == zero {
			added = append(added, response.DraftResponse)
			continue
		}
		editedByID[response.id] = response
	}
	for _, response := range stored {
		after, ok := editedByID[response.id]
		if !ok {
			removed = append(removed, response.id)
			continue
		}
		params := &responseUpdateParams{}
		changed := false
		if after.Name != response.Name {
			params.Name = optional.Of(after.Name)
			changed = true
		}
		if after.Description != response.Description {
			params.Description = optional.Of(after.Description)
			changed = true
		}
		if after.MessageType != response.MessageType {
			params.MessageType = optional.Of(after.MessageType)
			changed = true
		}
		if changed {
			if updated == nil {
				updated = map[ID]*responseUpdateParams{}
			}
			updated[response.id] = params
		}
	}
	return removed, updated, added
}

// newDraftResponses are the responses an edit gives, none of them stored yet.
func newDraftResponses[ID comparable](responses []DraftResponse, owner string) ([]draftResponse[ID], error) {
	drafts := make([]draftResponse[ID], 0, len(responses))
	for _, response := range responses {
		var err error
		drafts, err = addDraftResponse(drafts, response, owner)
		if err != nil {
			return nil, err
		}
	}
	return drafts, nil
}

func addDraftResponse[ID comparable](responses []draftResponse[ID], response DraftResponse, owner string) ([]draftResponse[ID], error) {
	if slices.ContainsFunc(responses, func(r draftResponse[ID]) bool { return r.Name == response.Name }) {
		return nil, conflictError("%s already has a response named %q", owner, response.Name)
	}
	return append(slices.Clone(responses), draftResponse[ID]{DraftResponse: response}), nil
}

func updateDraftResponse[ID comparable](responses []draftResponse[ID], name string, changes ResponseChanges, owner string) error {
	i := slices.IndexFunc(responses, func(r draftResponse[ID]) bool { return r.Name == name })
	if i < 0 {
		return missingResponseError(owner, name)
	}
	if changes.Name.IsSet() && !changes.Name.HasValue() {
		return validationError("the name of response %q of %s can't be cleared", name, owner)
	}
	if changes.Description.IsSet() && !changes.Description.HasValue() {
		return validationError("the description of response %q of %s can't be cleared", name, owner)
	}
	if changes.MessageType.IsSet() && (!changes.MessageType.HasValue() || changes.MessageType.Value() == nil) {
		return validationError("the message type of response %q of %s can't be cleared", name, owner)
	}
	if changes.Name.IsSet() && changes.Name.Value() != name &&
		slices.ContainsFunc(responses, func(r draftResponse[ID]) bool { return r.Name == changes.Name.Value() }) {
		return conflictError("%s already has a response named %q", owner, changes.Name.Value())
	}
	if changes.Name.IsSet() {
		responses[i].Name = changes.Name.Value()
	}
	if changes.Description.IsSet() {
		responses[i].Description = changes.Description.Value()
	}
	if changes.MessageType.IsSet() {
		responses[i].MessageType = changes.MessageType.Value()
	}
	return nil
}

func removeDraftResponse[ID comparable](responses []draftResponse[ID], name string, owner string) ([]draftResponse[ID], error) {
	i := slices.IndexFunc(responses, func(r draftResponse[ID]) bool { return r.Name == name })
	if i < 0 {
		return nil, missingResponseError(owner, name)
	}
	return slices.Delete(slices.Clone(responses), i, i+1), nil
}

// newCopyOfResponses are stored responses as new ones, to be written again
// elsewhere.
func newCopyOfResponses[ID comparable](responses []draftResponse[ID]) []draftResponse[ID] {
	copies := make([]draftResponse[ID], 0, len(responses))
	for _, response := range responses {
		copies = append(copies, draftResponse[ID]{DraftResponse: response.DraftResponse})
	}
	return copies
}

func responsesOf[ID comparable](drafts []draftResponse[ID]) []DraftResponse {
	responses := make([]DraftResponse, 0, len(drafts))
	for _, draft := range drafts {
		responses = append(responses, draft.DraftResponse)
	}
	return responses
}

func validationError(format string, args ...any) error {
	return errors.WithErrorCategory(fmt.Errorf(format, args...), errors.ErrorCategoryValidation)
}

func conflictError(format string, args ...any) error {
	return errors.WithErrorCategory(fmt.Errorf(format, args...), errors.ErrorCategoryConflict)
}

func missingInputError(name string) error {
	return errors.WithErrorCategory(fmt.Errorf("the mesh has no input named %q", name), errors.ErrorCategoryNotFound)
}

func missingLinkError(from, to configuration.AgentVersionID) error {
	return errors.WithErrorCategory(fmt.Errorf("the mesh has no link from agent version %s to %s",
		from.ExternalRepresentation(), to.ExternalRepresentation()), errors.ErrorCategoryNotFound)
}

func duplicateLinkError(from, to configuration.AgentVersionID) error {
	return conflictError("the mesh already has a link from agent version %s to %s",
		from.ExternalRepresentation(), to.ExternalRepresentation())
}

func missingResponseError(owner, name string) error {
	return errors.WithErrorCategory(fmt.Errorf("%s has no response named %q", owner, name), errors.ErrorCategoryNotFound)
}
