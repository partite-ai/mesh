package graph

import (
	"cmp"
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

var boundaryActions = map[model.BoundaryAction]boundary.Action{
	model.BoundaryActionConversationCreate:         boundary.ConversationCreate,
	model.BoundaryActionRequestCreate:              boundary.RequestCreate,
	model.BoundaryActionSkillProvide:               boundary.SkillProvide,
	model.BoundaryActionToolProvide:                boundary.ToolProvide,
	model.BoundaryActionMemorySearchProvide:        boundary.MemorySearchProvide,
	model.BoundaryActionConversationHistoryProvide: boundary.ConversationHistoryProvide,
	model.BoundaryActionToolCall:                   boundary.ToolCall,
}

var boundaryEffects = map[model.BoundaryEffect]boundary.Effect{
	model.BoundaryEffectDeny: boundary.Deny,
	model.BoundaryEffectAsk:  boundary.Ask,
}

var boundaryDecisionOutcomes = map[model.BoundaryDecisionOutcome]boundary.Outcome{
	model.BoundaryDecisionOutcomeAllow:     boundary.Allowed,
	model.BoundaryDecisionOutcomeDeny:      boundary.Denied,
	model.BoundaryDecisionOutcomeWouldDeny: boundary.WouldDeny,
	model.BoundaryDecisionOutcomeAsk:       boundary.Asked,
	model.BoundaryDecisionOutcomeWouldAsk:  boundary.WouldAsk,
}

var boundaryDecisionReasons = map[model.BoundaryDecisionReason]boundary.Reason{
	model.BoundaryDecisionReasonRule:  boundary.ReasonRule,
	model.BoundaryDecisionReasonError: boundary.ReasonError,
}

// boundaryDecisionOf is decision as GraphQL shows it.
func boundaryDecisionOf(decision *boundary.Decision) (*model.BoundaryDecision, error) {
	shown := &model.BoundaryDecision{
		ID:            decision.ID,
		Action:        key(boundaryActions, decision.Action),
		Outcome:       key(boundaryDecisionOutcomes, decision.Outcome),
		Boundary:      nonEmptyPtr(decision.Boundary),
		Rule:          nonEmptyPtr(decision.Rule),
		Message:       nonEmptyPtr(decision.Message),
		Tracing:       decision.Tracing,
		Boundaries:    make([]*model.BoundaryDecisionBoundary, 0, len(decision.Boundaries)),
		Rules:         make([]*model.BoundaryRuleEvaluation, 0, len(decision.Rules)),
		Modifications: make([]*model.BoundaryModificationEvaluation, 0, len(decision.Modifications)),
		Variables:     decision.Variables,
		DecidedAt:     decision.DecidedAt,
	}
	if decision.Reason != "" {
		reason := key(boundaryDecisionReasons, decision.Reason)
		shown.Reason = &reason
	}
	if decision.Tags != nil {
		shown.Tags = decision.Tags.List()
	}
	if decision.Arguments != nil {
		shown.Arguments = decision.Arguments
	}
	for _, checked := range decision.Boundaries {
		id, err := common.ParseID[configuration.Boundary](checked.ID)
		if err != nil {
			return nil, err
		}
		shown.Boundaries = append(shown.Boundaries, &model.BoundaryDecisionBoundary{ID: id, Name: checked.Name})
	}
	for _, rule := range decision.Rules {
		whenError, _ := rule.When.(string)
		shown.Rules = append(shown.Rules, &model.BoundaryRuleEvaluation{
			Boundary:   rule.Boundary,
			Name:       rule.Name,
			Effect:     key(boundaryEffects, rule.Effect),
			Applies:    rule.When == true,
			Error:      nonEmptyPtr(strings.TrimPrefix(whenError, "error: ")),
			ReportOnly: rule.ReportOnly,
		})
	}
	for _, modification := range decision.Modifications {
		failure, _ := modification.When.(string)
		failure = cmp.Or(modification.Error, strings.TrimPrefix(failure, "error: "))
		shown.Modifications = append(shown.Modifications, &model.BoundaryModificationEvaluation{
			Boundary: modification.Boundary,
			Name:     modification.Name,
			Applied:  modification.Applied,
			Error:    nonEmptyPtr(failure),
		})
	}
	return shown, nil
}

// key is the key of value in m, or the zero key when no key has it.
func key[K comparable, V comparable](m map[K]V, value V) K {
	for k, v := range m {
		if v == value {
			return k
		}
	}
	var zero K
	return zero
}

// boundaryRulesFromInput are rules as input gives them.
func boundaryRulesFromInput(rules []*model.BoundaryRuleInput) []boundary.RuleDefinition {
	written := make([]boundary.RuleDefinition, 0, len(rules))
	for _, rule := range rules {
		written = append(written, boundary.RuleDefinition{
			Name:       rule.Name,
			Action:     boundaryActions[rule.Action],
			When:       stringValue(rule.When.Value()),
			Effect:     boundaryEffects[rule.Effect],
			Message:    stringValue(rule.Message.Value()),
			ReportOnly: boolValue(rule.ReportOnly.Value()),
		})
	}
	return written
}

// boundaryModificationsFromInput are modifications as input gives them. A
// tag or argument set twice by one modification is a validation error.
func boundaryModificationsFromInput(modifications []*model.BoundaryModificationInput) ([]boundary.ModificationDefinition, error) {
	written := make([]boundary.ModificationDefinition, 0, len(modifications))
	for _, modification := range modifications {
		setTags, err := namedExpressions(modification.Name, "setTags", modification.SetTags.Value())
		if err != nil {
			return nil, err
		}
		setArguments, err := namedExpressions(modification.Name, "setArguments", modification.SetArguments.Value())
		if err != nil {
			return nil, err
		}
		written = append(written, boundary.ModificationDefinition{
			Name:         modification.Name,
			Action:       boundaryActions[modification.Action],
			When:         stringValue(modification.When.Value()),
			SetTags:      setTags,
			SetTracing:   stringValue(modification.SetTracing.Value()),
			SetArguments: setArguments,
		})
	}
	return written, nil
}

func namedExpressions(modification, field string, input []*model.BoundaryNamedExpressionInput) (map[string]string, error) {
	if len(input) == 0 {
		return nil, nil
	}
	expressions := make(map[string]string, len(input))
	for _, named := range input {
		if _, ok := expressions[named.Name]; ok {
			return nil, validationError("modification %q: %s sets %s twice", modification, field, named.Name)
		}
		expressions[named.Name] = named.Expression
	}
	return expressions, nil
}

// checkBoundary compiles a boundary's definition from input. One that isn't a
// valid boundary is a validation error listing every problem.
func checkBoundary(definition *boundary.Definition) error {
	_, err := boundary.Compile("", definition)
	if definitionErr, ok := errors.AsT[*boundary.DefinitionError](err); ok {
		return validationError("the boundary is not valid: %s", definitionErr.Error())
	}
	return err
}

// namedExpressionsForOutput are named expressions in name order.
func namedExpressionsForOutput(expressions map[string]string) []*model.BoundaryNamedExpression {
	out := make([]*model.BoundaryNamedExpression, 0, len(expressions))
	for _, name := range slices.Sorted(maps.Keys(expressions)) {
		out = append(out, &model.BoundaryNamedExpression{Name: name, Expression: expressions[name]})
	}
	return out
}

// boolValue is the value v points to, or false when v is nil.
func boolValue(v *bool) bool {
	return v != nil && *v
}

// nonEmptyPtr is a pointer to value, or nil when it is empty.
func nonEmptyPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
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
		if err != nil {
			return nil, explainedNotFound(err, "access point not found")
		}
		accessPointID = accessPoint.ID.ExternalRepresentation()
	}
	caller := boundary.Caller{Kind: boundary.CallerAPIKey}
	switch {
	case input.Action != model.BoundaryActionConversationCreate && input.Action != model.BoundaryActionRequestCreate:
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
		return boundary.CheckConversationCreate(ctx, boundaries, attributes, mesh, route, conversation), nil
	case model.BoundaryActionRequestCreate:
		intent := ""
		if name := input.Intent.Value(); name != nil {
			intent = *name
		}
		return boundary.CheckRequestCreate(ctx, boundaries, attributes, mesh, route, conversation, intent, request), nil
	case model.BoundaryActionToolCall:
		tool, err := r.explainedTool(ctx, input.Tool.Value())
		if err != nil {
			return nil, err
		}
		arguments, ok := input.Arguments.Value().(map[string]any)
		if input.Arguments.Value() != nil && !ok {
			return nil, validationError("arguments must be a JSON object")
		}
		return boundary.CheckToolCall(ctx, boundaries, mesh, conversation, request, tool, boundary.NewJSONObject(arguments)), nil
	}
	provided, err := r.explainedProvided(ctx, input)
	if err != nil {
		return nil, err
	}
	return boundary.CheckProvide(ctx, boundaries, mesh, conversation, request, provided), nil
}

// explainedProvided is what an action that provides an agent something is
// explained for.
func (r *Resolver) explainedProvided(ctx context.Context, input model.BoundaryExplainInput) (boundary.Provided, error) {
	switch input.Action {
	case model.BoundaryActionSkillProvide:
		id := input.SkillID.Value()
		if id == nil {
			return nil, validationError("skillID is required for SKILL_PROVIDE")
		}
		skill, err := r.skillQueries.GetSkill(ctx, *id)
		if err != nil {
			return nil, explainedNotFound(err, "skill not found")
		}
		return boundary.Skill{ID: id.ExternalRepresentation(), Name: skill.Name}, nil
	case model.BoundaryActionToolProvide:
		return r.explainedTool(ctx, input.Tool.Value())
	}
	id := input.MemoryProfileID.Value()
	if id == nil {
		return nil, validationError("memoryProfileID is required for %s", input.Action)
	}
	profile, err := r.explainedMemoryProfile(ctx, id.ExternalRepresentation())
	if err != nil {
		return nil, err
	}
	if input.Action == model.BoundaryActionConversationHistoryProvide {
		return boundary.ConversationHistory{Profile: *profile}, nil
	}
	return boundary.MemorySearch{Name: stringValue(input.MemorySearchName.Value()), Profile: *profile}, nil
}

// explainedTool is the tool TOOL_PROVIDE or TOOL_CALL is explained for.
func (r *Resolver) explainedTool(ctx context.Context, input *model.BoundaryToolInput) (boundary.Tool, error) {
	if input == nil {
		return boundary.Tool{}, validationError("tool is required")
	}
	name := stringValue(input.Name.Value())
	sourceID := stringValue(input.SourceID.Value())
	if sourceID == "" && (input.SourceKind == model.BoundaryToolSourceKindMcp || input.SourceKind == model.BoundaryToolSourceKindParticle) {
		return boundary.Tool{}, validationError("sourceID is required for a %s tool", input.SourceKind)
	}
	switch input.SourceKind {
	case model.BoundaryToolSourceKindMcp:
		id, err := common.ParseID[configuration.McpConnection](sourceID)
		if err != nil {
			return boundary.Tool{}, validationError("sourceID isn't an MCP connection ID")
		}
		connection, err := r.mcpConnectionQueries.GetMcpConnectionByID(ctx, id)
		if err != nil {
			return boundary.Tool{}, explainedNotFound(err, "MCP connection not found")
		}
		return boundary.MCPTool(sourceID, connection.Name, name), nil
	case model.BoundaryToolSourceKindParticle:
		id, err := common.ParseID[configuration.InstalledParticle](sourceID)
		if err != nil {
			return boundary.Tool{}, validationError("sourceID isn't an installed particle ID")
		}
		installed, err := r.installedParticleQueries.GetInstalledParticle(ctx, id)
		if err != nil {
			return boundary.Tool{}, explainedNotFound(err, "installed particle not found")
		}
		return boundary.ParticleTool(sourceID, installed.Name, name), nil
	case model.BoundaryToolSourceKindClientTask:
		return boundary.ClientTaskTool(name), nil
	case model.BoundaryToolSourceKindSkill:
		return boundary.SkillTool(name), nil
	case model.BoundaryToolSourceKindMemory:
		operation := input.MemoryOperation.Value()
		if operation == nil {
			return boundary.Tool{}, validationError("memoryOperation is required for a MEMORY tool")
		}
		var profile *boundary.MemoryProfile
		if sourceID != "" {
			var err error
			if profile, err = r.explainedMemoryProfile(ctx, sourceID); err != nil {
				return boundary.Tool{}, err
			}
		}
		return boundary.MemoryTool(profile, strings.ToLower(string(*operation)), name), nil
	}
	return boundary.ResourceReaderTool(), nil
}

// explainedMemoryProfile is the memory interaction profile of id.
func (r *Resolver) explainedMemoryProfile(ctx context.Context, id string) (*boundary.MemoryProfile, error) {
	profileID, err := common.ParseID[configuration.MemoryInteractionProfile](id)
	if err != nil {
		return nil, validationError("%s isn't a memory interaction profile ID", id)
	}
	profile, err := r.memoryInteractionProfileQueries.GetMemoryInteractionProfile(ctx, profileID)
	if err != nil {
		return nil, explainedNotFound(err, "memory profile not found")
	}
	return &boundary.MemoryProfile{ID: id, Name: profile.Name}, nil
}

// explainedNotFound is err from looking up what an explained action names,
// with message when what it names isn't there.
func explainedNotFound(err error, message string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errors.Enhanced(err).WithCategory(errors.ErrorCategoryNotFound).WithUserMessage(message)
	}
	return err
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
	case input.MeshVersion.Value() != nil && input.MeshVersionLabel.Value() == nil && input.Latest.Value() == nil:
		version, err = r.meshVersionQueries.GetMeshVersionByOrdinal(ctx, *meshID, *input.MeshVersion.Value())
	case input.MeshVersionLabel.Value() != nil && input.MeshVersion.Value() == nil && input.Latest.Value() == nil:
		version, err = r.meshVersionQueries.GetMeshVersionByLabel(ctx, *meshID, *input.MeshVersionLabel.Value())
	case input.Latest.Value() != nil && *input.Latest.Value() && input.MeshVersion.Value() == nil && input.MeshVersionLabel.Value() == nil:
		version, err = r.meshVersionQueries.GetLatestMeshVersion(ctx, *meshID)
	default:
		return nil, validationError("with meshID, name exactly one of meshVersion, meshVersionLabel and latest")
	}
	if err != nil {
		return nil, explainedNotFound(err, "mesh version or route not found")
	}
	return version, nil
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
