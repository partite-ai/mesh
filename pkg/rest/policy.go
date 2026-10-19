package rest

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/policy"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
)

// PolicySource resolves the mesh version and route a policy check is on, as
// rules see them, and finds the policy sets that apply for a caller through
// accessPointID, in the order they are checked. routeID and accessPointID
// are empty when there is none.
type PolicySource interface {
	ResolvePolicyTarget(ctx context.Context, meshVersionID, routeID, accessPointID string) (policy.Mesh, *policy.Route, []policy.Set, error)
}

// DecisionRecorder keeps the decisions an admin may need to look up:
// refusals, and what report-only rules would have refused.
type DecisionRecorder interface {
	RecordDecision(ctx context.Context, decision *policy.Decision) error
}

type decisionRecorderKey struct{}

// pendingDecisions holds the decisions made while a request is served, for
// recordDecisions to write once it has been.
type pendingDecisions struct {
	mu        sync.Mutex
	decisions []*policy.Decision
}

func (p *pendingDecisions) RecordDecision(ctx context.Context, decision *policy.Decision) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.decisions = append(p.decisions, decision)
	return nil
}

// recordDecisions gives the requests next serves a recorder, found with
// decisionRecorderFromContext, and writes what was recorded to store once
// next has served the request. That keeps a refusal even though the
// transaction it was made in rolls back.
func recordDecisions(store DecisionRecorder, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pending := &pendingDecisions{}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), decisionRecorderKey{}, DecisionRecorder(pending))))
		for _, decision := range pending.decisions {
			if err := store.RecordDecision(r.Context(), decision); err != nil {
				log.LogAttrs(r.Context(), slog.LevelError, "error recording policy decision", slog.String("decision_id", decision.ID), slog.Any("error", err))
			}
		}
	})
}

// decisionRecorderFromContext returns the recorder recordDecisions gave the
// request, or nil outside one.
func decisionRecorderFromContext(ctx context.Context) DecisionRecorder {
	recorder, _ := ctx.Value(decisionRecorderKey{}).(DecisionRecorder)
	return recorder
}

// policyTarget is the mesh version and route a check is on. routeID is
// empty when there is none.
type policyTarget struct {
	meshVersionID string
	routeID       string
}

// policyCheck is a typed check from package policy, given what it is on and
// the policy sets that apply.
type policyCheck func(mesh policy.Mesh, route *policy.Route, sets []policy.Set) *policy.Decision

// policyChecker runs policy checks for the APIs.
type policyChecker struct {
	source PolicySource
}

// refusal resolves target for caller and runs check, giving a decision that
// isn't an allow to recorder; a nil recorder records nothing. It returns the
// decision when the action is refused, and nil when it is allowed.
func (c policyChecker) refusal(ctx context.Context, recorder DecisionRecorder, target policyTarget, caller policy.Caller, check policyCheck) (*policy.Decision, error) {
	mesh, route, sets, err := c.source.ResolvePolicyTarget(ctx, target.meshVersionID, target.routeID, caller.AccessPointID)
	if err != nil {
		return nil, errors.Enhanced(err).WithUserMessage("error checking policies")
	}
	decision := check(mesh, route, sets)
	if decision.Outcome != policy.Allowed && recorder != nil {
		// A decision that can't be recorded still holds, so the failure is
		// only logged.
		if err := recorder.RecordDecision(ctx, decision); err != nil {
			log.LogAttrs(ctx, slog.LevelError, "error recording policy decision", slog.String("decision_id", decision.ID), slog.Any("error", err))
		}
	}
	if !decision.Refused() {
		return nil, nil
	}
	return decision, nil
}

// refusalResponse is refusal for the REST API: the response that refuses the
// action, or nil.
func (c policyChecker) refusalResponse(ctx context.Context, recorder DecisionRecorder, target policyTarget, caller policy.Caller, check policyCheck) response {
	decision, err := c.refusal(ctx, recorder, target, caller, check)
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error checking policies", slog.Any("error", err))
		return errorResponse{err}
	}
	if decision == nil {
		return nil
	}
	return policyRefusalResponse{decision: decision, showRule: seesRuleNames(caller)}
}

// listedIntents returns the intents, in order, for which caller may make
// request in conversation on target.
func (c policyChecker) listedIntents(ctx context.Context, target policyTarget, caller policy.Caller, conversation policy.Conversation, request policy.Request, intents []string) ([]string, error) {
	mesh, route, sets, err := c.source.ResolvePolicyTarget(ctx, target.meshVersionID, target.routeID, caller.AccessPointID)
	if err != nil {
		return nil, errors.Enhanced(err).WithUserMessage("error checking policies")
	}
	return policy.ListedIntents(sets, caller, mesh, route, conversation, request, intents), nil
}

// seesRuleNames is whether a refusal may name the policy and rule that
// refused caller. A caller through an access point is not told how things
// are set up.
func seesRuleNames(caller policy.Caller) bool {
	return caller.Kind != policy.CallerAccessPoint
}

// refusalMessage is what a refused caller is told: the denying rule's
// message, or a generic one.
func refusalMessage(decision *policy.Decision) string {
	switch {
	case decision.Message != "":
		return decision.Message
	case decision.Reason == policy.ReasonError:
		return "a policy could not be checked"
	case decision.Reason == policy.ReasonNoAllow:
		return "no policy allows this"
	default:
		return "a policy does not allow this"
	}
}

// policyRefusalResponse is a 403 problem with the decision ID an admin looks
// the decision up by. Only a caller not through an access point is told the
// policy and rule.
type policyRefusalResponse struct {
	decision *policy.Decision
	showRule bool
}

func (r policyRefusalResponse) CanCommit() bool {
	return false
}

func (r policyRefusalResponse) WriteResponse(w http.ResponseWriter) {
	problem := map[string]any{
		"type":        "about:blank",
		"title":       http.StatusText(http.StatusForbidden),
		"status":      http.StatusForbidden,
		"detail":      refusalMessage(r.decision),
		"decision_id": r.decision.ID,
	}
	if r.showRule && r.decision.Rule != "" {
		problem["policy"] = r.decision.Policy
		problem["rule"] = r.decision.Rule
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(problem)
}

// refusalText is a refusal of caller as one line of text, for AG-UI and MCP,
// which have no place for the decision ID of its own.
func refusalText(decision *policy.Decision, caller policy.Caller) string {
	text := refusalMessage(decision) + " (decision " + decision.ID
	if seesRuleNames(caller) && decision.Rule != "" {
		text += ", policy " + decision.Policy + ", rule " + decision.Rule
	}
	return text + ")"
}

// conversationTarget is the target of a request in an existing conversation.
func conversationTarget(convo *runtime.Conversation) policyTarget {
	return policyTarget{meshVersionID: string(convo.MeshVersionID), routeID: convo.RouteID.Value()}
}

// conversationAttributes is an existing conversation as rules see it.
func conversationAttributes(convo *runtime.Conversation) policy.Conversation {
	return policy.Conversation{
		Tags:       policy.TagMap(convo.ConversationTags),
		ExternalID: convo.ExternalID.Value(),
		Tracing:    convo.ConversationTracingEnabled,
	}
}

// newConversationAttributes is a conversation about to be created with
// settings, as rules see it.
func newConversationAttributes(settings *newConversationSettings) policy.Conversation {
	return policy.Conversation{
		Tags:       policy.TagMap(settings.Tags),
		ExternalID: settings.ExternalID.Value(),
		Tracing:    !settings.Tracing.HasValue() || settings.Tracing.Value(),
	}
}

// requestAttributes is a request about to be created, as rules see it.
func requestAttributes(tags []*conversation.Tag) policy.Request {
	requestTags := make(policy.Tags, len(tags))
	for _, tag := range tags {
		if tag != nil {
			requestTags[tag.Name] = append(requestTags[tag.Name], tag.Value)
		}
	}
	return policy.Request{Tags: requestTags}
}
