package graph

import (
	"context"
	"database/sql"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// parseBoundary checks a boundary document from input. A document that isn't a
// valid boundary is a validation error listing every problem.
func parseBoundary(document string) (*boundary.Boundary, error) {
	parsed, err := boundary.Parse("", document)
	if parseErr, ok := errors.AsT[*boundary.ParseError](err); ok {
		return nil, validationError("the boundary is not valid: %s", parseErr.Error())
	}
	return parsed, err
}

// boundaryWarnings is what is likely wrong with a stored boundary. A document
// that no longer parses, as when a later mesh reads boundaries differently, is
// one.
func boundaryWarnings(stored *configuration.Boundary) []string {
	if _, err := boundary.Parse(stored.ID.ExternalRepresentation(), stored.Document); err != nil {
		return []string{err.Error()}
	}
	return []string{}
}

// setMeshBoundaries replaces the boundaries attached to a mesh.
func (r *Resolver) setMeshBoundaries(ctx context.Context, meshID configuration.MeshID, associations []*model.NewBoundaryMeshAssociation) error {
	if err := r.boundaryQueries.DetachMeshBoundaries(ctx, meshID); err != nil {
		return err
	}
	attached := make(map[configuration.BoundaryID]bool, len(associations))
	for _, association := range associations {
		if attached[association.BoundaryID] {
			continue
		}
		if err := r.boundaryQueries.AttachMeshBoundary(ctx, meshID, association.BoundaryID); err != nil {
			return err
		}
		attached[association.BoundaryID] = true
	}
	return nil
}

// setAccessPointBoundaries replaces the boundaries attached to an access point.
func (r *Resolver) setAccessPointBoundaries(ctx context.Context, accessPointID configuration.AccessPointID, associations []*model.NewBoundaryAccessPointAssociation) error {
	if err := r.boundaryQueries.DetachAccessPointBoundaries(ctx, accessPointID); err != nil {
		return err
	}
	attached := make(map[configuration.BoundaryID]bool, len(associations))
	for _, association := range associations {
		if attached[association.BoundaryID] {
			continue
		}
		if err := r.boundaryQueries.AttachAccessPointBoundary(ctx, accessPointID, association.BoundaryID); err != nil {
			return err
		}
		attached[association.BoundaryID] = true
	}
	return nil
}

var boundaryCallerKinds = map[model.BoundaryCallerKind]boundary.CallerKind{
	model.BoundaryCallerKindAPIKey:      boundary.CallerAPIKey,
	model.BoundaryCallerKindUser:        boundary.CallerUser,
	model.BoundaryCallerKindAccessPoint: boundary.CallerAccessPoint,
}

// explainBoundaryDecision decides an action as a check would, without running
// or recording anything.
func (r *Resolver) explainBoundaryDecision(ctx context.Context, input model.BoundaryExplainInput) (*boundary.Decision, error) {
	version, err := r.explainedMeshVersion(ctx, input)
	if err != nil {
		return nil, err
	}

	accessPointID := ""
	if id := input.AccessPointID.Value(); id != nil {
		accessPoint, err := r.accessPointQueries.GetAccessPoint(ctx, *id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.Enhanced(err).WithCategory(errors.ErrorCategoryNotFound).WithUserMessage("access point not found")
		}
		if err != nil {
			return nil, err
		}
		accessPointID = accessPoint.ID.ExternalRepresentation()
	}
	caller := boundary.Caller{Kind: boundary.CallerAPIKey}
	switch {
	case input.Action == model.BoundaryActionContextInject || input.Action == model.BoundaryActionToolCall:
		caller = boundary.Caller{}
	case input.Caller.Value() != nil:
		if caller, err = explainedCaller(input.Caller.Value(), accessPointID); err != nil {
			return nil, err
		}
	}
	routeID := ""
	if id := input.RouteID.Value(); id != nil {
		routeID = id.ExternalRepresentation()
	}
	mesh, route, attributes, boundaries, err := r.boundarySource.ResolveBoundaryTarget(ctx, version.ID.ExternalRepresentation(), routeID, accessPointID, caller)
	if err != nil {
		return nil, err
	}

	conversation := boundary.Conversation{
		Tags:    boundary.TagMap(input.ConversationTags.Value()),
		Tracing: input.ConversationTracing,
	}
	if externalID := input.ConversationExternalID.Value(); externalID != nil {
		conversation.ExternalID = *externalID
	}
	request := boundary.Request{Tags: boundary.TagMap(input.RequestTags.Value())}
	switch input.Action {
	case model.BoundaryActionConversationCreate:
		return boundary.CheckConversationCreate(boundaries, attributes, mesh, route, conversation), nil
	case model.BoundaryActionContextInject:
		injection, err := explainedInjection(input.Injection.Value())
		if err != nil {
			return nil, err
		}
		return boundary.CheckContextInject(boundaries, mesh, route, conversation, request, injection), nil
	case model.BoundaryActionToolCall:
		tool, err := explainedTool(input.Tool.Value())
		if err != nil {
			return nil, err
		}
		arguments, ok := input.Arguments.Value().(map[string]any)
		if input.Arguments.Value() != nil && !ok {
			return nil, validationError("arguments must be a JSON object")
		}
		return boundary.CheckToolCall(boundaries, mesh, route, conversation, request, tool, boundary.NewJSONObject(arguments)), nil
	}
	intent := ""
	if name := input.Intent.Value(); name != nil {
		intent = *name
	}
	return boundary.CheckRequestCreate(boundaries, attributes, mesh, route, conversation, intent, request), nil
}

// explainedInjection is what CONTEXT_INJECT is explained for.
func explainedInjection(input *model.BoundaryInjectionInput) (boundary.Injection, error) {
	if input == nil {
		return boundary.Injection{}, validationError("injection is required for CONTEXT_INJECT")
	}
	name := stringValue(input.Name.Value())
	switch input.Kind {
	case model.BoundaryInjectionKindSkill:
		return boundary.Skill{ID: stringValue(input.ID.Value()), Name: name}.Injection(), nil
	case model.BoundaryInjectionKindMemoryProfile:
		return boundary.MemoryProfile{ID: stringValue(input.ID.Value()), Name: name}.Injection(), nil
	case model.BoundaryInjectionKindMcpTool:
		return boundary.MCPTool{ConnectionID: stringValue(input.ConnectionID.Value()), Name: name}.Injection(), nil
	case model.BoundaryInjectionKindParticleTool:
		return boundary.ParticleTool{InstalledParticleID: stringValue(input.InstalledParticleID.Value()), Name: name}.Injection(), nil
	case model.BoundaryInjectionKindTask:
		return boundary.Task{Name: name}.Injection(), nil
	}
	return boundary.ResourceReader{}.Injection(), nil
}

// explainedTool is the tool TOOL_CALL is explained for.
func explainedTool(input *model.BoundaryToolInput) (boundary.Tool, error) {
	if input == nil {
		return boundary.Tool{}, validationError("tool is required for TOOL_CALL")
	}
	name := stringValue(input.Name.Value())
	switch input.Kind {
	case model.BoundaryToolKindMcpTool:
		return boundary.MCPTool{ConnectionID: stringValue(input.ConnectionID.Value()), Name: name}.Tool(), nil
	case model.BoundaryToolKindParticleTool:
		return boundary.ParticleTool{InstalledParticleID: stringValue(input.InstalledParticleID.Value()), Name: name}.Tool(), nil
	case model.BoundaryToolKindTask:
		return boundary.Task{Name: name}.Tool(), nil
	case model.BoundaryToolKindSkillTool:
		return boundary.SkillTool{Name: name}.Tool(), nil
	case model.BoundaryToolKindMemoryTool:
		return boundary.MemoryTool{ProfileID: stringValue(input.ProfileID.Value()), Operation: stringValue(input.Operation.Value()), Name: name}.Tool(), nil
	}
	return boundary.ResourceReader{}.Tool(), nil
}

// explainedMeshVersion is the mesh version an explained action is on.
func (r *Resolver) explainedMeshVersion(ctx context.Context, input model.BoundaryExplainInput) (*configuration.MeshVersion, error) {
	meshID := input.MeshID.Value()
	routeID := input.RouteID.Value()
	if (meshID == nil) == (routeID == nil) {
		return nil, validationError("name exactly one of meshID and routeID")
	}
	var version *configuration.MeshVersion
	var err error
	switch {
	case routeID != nil:
		version, err = r.routeProvider.GetRouteVersion(ctx, *routeID)
	case input.MeshVersion.Value() != nil && input.MeshVersionLabel.Value() == nil && input.Draft.Value() == nil:
		version, err = r.meshVersionQueries.GetMeshVersionByOrdinal(ctx, *meshID, *input.MeshVersion.Value())
	case input.MeshVersionLabel.Value() != nil && input.MeshVersion.Value() == nil && input.Draft.Value() == nil:
		version, err = r.meshVersionQueries.GetMeshVersionByLabel(ctx, *meshID, *input.MeshVersionLabel.Value())
	case input.Draft.Value() != nil && *input.Draft.Value() && input.MeshVersion.Value() == nil && input.MeshVersionLabel.Value() == nil:
		version, err = r.meshVersionQueries.GetDraftMeshVersion(ctx, *meshID)
	default:
		return nil, validationError("with meshID, name exactly one of meshVersion, meshVersionLabel and draft")
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.Enhanced(err).WithCategory(errors.ErrorCategoryNotFound).WithUserMessage("mesh version or route not found")
	}
	return version, err
}

// explainedCaller is the caller an explained action is checked for. A caller
// through an access point comes through accessPointID.
func explainedCaller(input *model.BoundaryCallerInput, accessPointID string) (boundary.Caller, error) {
	caller := boundary.Caller{Kind: boundaryCallerKinds[input.Kind]}
	if caller.Kind == boundary.CallerAccessPoint {
		if accessPointID == "" {
			return caller, validationError("an ACCESS_POINT caller needs accessPointID")
		}
		caller.AccessPointID = accessPointID
	}
	if subject := input.Subject.Value(); subject != nil {
		caller.Subject = *subject
	}
	if claims := input.Claims.Value(); claims != nil {
		object, ok := claims.(map[string]any)
		if !ok {
			return caller, validationError("claims must be a JSON object")
		}
		caller.Claims = object
	}
	return caller, nil
}
