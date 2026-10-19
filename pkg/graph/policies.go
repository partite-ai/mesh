package graph

import (
	"context"
	"database/sql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/policy"
)

// parsePolicy checks a policy document from input. A document that isn't a
// valid policy is a validation error listing every problem.
func parsePolicy(document string) (*policy.Policy, error) {
	parsed, err := policy.Parse("", document)
	if parseErr, ok := errors.AsT[*policy.ParseError](err); ok {
		return nil, validationError("the policy is not valid: %s", parseErr.Error())
	}
	return parsed, err
}

// policyWarnings is what is likely wrong with a stored policy. A document
// that no longer parses, as when a later mesh reads policies differently, is
// one.
func policyWarnings(stored *configuration.Policy) []string {
	parsed, err := policy.Parse(stored.ID.ExternalRepresentation(), stored.Document)
	if err != nil {
		return []string{err.Error()}
	}
	return append([]string{}, parsed.Warnings()...)
}

// setMeshPolicies replaces the policies attached to a mesh.
func (r *Resolver) setMeshPolicies(ctx context.Context, meshID configuration.MeshID, associations []*model.NewPolicyMeshAssociation) error {
	if err := r.policyQueries.DetachMeshPolicies(ctx, meshID); err != nil {
		return err
	}
	attached := make(map[configuration.PolicyID]bool, len(associations))
	for _, association := range associations {
		if attached[association.PolicyID] {
			continue
		}
		if err := r.policyQueries.AttachMeshPolicy(ctx, meshID, association.PolicyID); err != nil {
			return err
		}
		attached[association.PolicyID] = true
	}
	return nil
}

// setAccessPointPolicies replaces the policies attached to an access point.
func (r *Resolver) setAccessPointPolicies(ctx context.Context, accessPointID configuration.AccessPointID, associations []*model.NewPolicyAccessPointAssociation) error {
	if err := r.policyQueries.DetachAccessPointPolicies(ctx, accessPointID); err != nil {
		return err
	}
	attached := make(map[configuration.PolicyID]bool, len(associations))
	for _, association := range associations {
		if attached[association.PolicyID] {
			continue
		}
		if err := r.policyQueries.AttachAccessPointPolicy(ctx, accessPointID, association.PolicyID); err != nil {
			return err
		}
		attached[association.PolicyID] = true
	}
	return nil
}

var policyCallerKinds = map[model.PolicyCallerKind]policy.CallerKind{
	model.PolicyCallerKindAPIKey:      policy.CallerAPIKey,
	model.PolicyCallerKindUser:        policy.CallerUser,
	model.PolicyCallerKindAccessPoint: policy.CallerAccessPoint,
}

// explainPolicyDecision decides an action as a check would, without running
// or recording anything.
func (r *Resolver) explainPolicyDecision(ctx context.Context, input model.PolicyExplainInput) (*policy.Decision, error) {
	version, err := r.explainedMeshVersion(ctx, input)
	if err != nil {
		return nil, err
	}

	caller, err := r.explainedCaller(ctx, input.Caller)
	if err != nil {
		return nil, err
	}
	routeID := ""
	if id := input.RouteID.Value(); id != nil {
		routeID = id.ExternalRepresentation()
	}
	mesh, route, sets, err := r.policySource.ResolvePolicyTarget(ctx, version.ID.ExternalRepresentation(), routeID, caller.AccessPointID)
	if err != nil {
		return nil, err
	}

	conversation := policy.Conversation{
		Tags:    policy.TagMap(input.ConversationTags.Value()),
		Tracing: input.ConversationTracing,
	}
	if externalID := input.ConversationExternalID.Value(); externalID != nil {
		conversation.ExternalID = *externalID
	}
	intent := ""
	if name := input.Intent.Value(); name != nil {
		intent = *name
	}
	if input.Action == model.PolicyActionConversationCreate {
		return policy.CheckConversationCreate(sets, caller, mesh, route, conversation), nil
	}
	request := policy.Request{Tags: policy.TagMap(input.RequestTags.Value())}
	return policy.CheckRequestCreate(sets, caller, mesh, route, conversation, intent, request), nil
}

// explainedMeshVersion is the mesh version an explained action is on.
func (r *Resolver) explainedMeshVersion(ctx context.Context, input model.PolicyExplainInput) (*configuration.MeshVersion, error) {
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
// through an access point carries the access point's tags.
func (r *Resolver) explainedCaller(ctx context.Context, input *model.PolicyCallerInput) (policy.Caller, error) {
	caller := policy.Caller{Kind: policyCallerKinds[input.Kind]}
	accessPointID := input.AccessPointID.Value()
	if (caller.Kind == policy.CallerAccessPoint) != (accessPointID != nil) {
		return caller, validationError("accessPointID is required for ACCESS_POINT and only for it")
	}
	if accessPointID != nil {
		accessPoint, err := r.accessPointQueries.GetAccessPoint(ctx, *accessPointID)
		if errors.Is(err, sql.ErrNoRows) {
			return caller, errors.Enhanced(err).WithCategory(errors.ErrorCategoryNotFound).WithUserMessage("access point not found")
		}
		if err != nil {
			return caller, err
		}
		caller.AccessPointID = accessPoint.ID.ExternalRepresentation()
		caller.AccessPointTags = accessPoint.Tags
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
