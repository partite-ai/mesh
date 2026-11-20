package rest

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
)

// BoundarySource resolves the mesh version, route and caller of a boundary
// check, as rules see them, and finds the boundary boundaries that apply, in the
// order they are checked: the mesh's, and those of accessPointID, the access
// point the conversation is created or was created through. routeID and
// accessPointID are empty when there is none.
type BoundarySource interface {
	ResolveBoundaryTarget(ctx context.Context, meshVersionID, routeID, accessPointID string, caller boundary.Caller) (boundary.Mesh, *boundary.Route, boundary.CallerAttributes, []*boundary.Boundary, error)
}

// DecisionRecorder keeps the decisions an admin may need to look up:
// refusals, and what report-only rules would have refused.
type DecisionRecorder interface {
	RecordDecision(ctx context.Context, decision *boundary.Decision) error
}

type decisionRecorderKey struct{}

// pendingDecisions holds the decisions made while a request is served, for
// recordDecisions to write once it has been.
type pendingDecisions struct {
	mu        sync.Mutex
	decisions []*boundary.Decision
}

func (p *pendingDecisions) RecordDecision(ctx context.Context, decision *boundary.Decision) error {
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
		// By now the client may have gone, which cancels the request's
		// context, and the decisions are kept all the same. Writing them is
		// best effort, so it gets a second.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Second)
		defer cancel()
		for _, decision := range pending.decisions {
			if err := store.RecordDecision(ctx, decision); err != nil {
				log.LogAttrs(ctx, slog.LevelError, "error recording boundary decision", slog.String("decision_id", decision.ID), slog.Any("error", err))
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

// boundaryTarget is the conversation a check is on: its mesh version, its
// route and the access point it is created or was created through, whose
// boundaries apply to everything in it. routeID and accessPointID are empty
// when there is none.
type boundaryTarget struct {
	meshVersionID string
	routeID       string
	accessPointID string
}

// boundaryCheck is a typed check from package boundary, given what it is on and
// the boundary boundaries that apply.
type boundaryCheck func(mesh boundary.Mesh, route *boundary.Route, caller boundary.CallerAttributes, boundaries []*boundary.Boundary) *boundary.Decision

// boundaryChecker runs boundary checks for the APIs.
type boundaryChecker struct {
	source BoundarySource
}

// decide resolves target for caller and runs check, giving a decision that
// isn't an allow to recorder; a nil recorder records nothing.
func (c boundaryChecker) decide(ctx context.Context, recorder DecisionRecorder, target boundaryTarget, caller boundary.Caller, check boundaryCheck) (*boundary.Decision, error) {
	mesh, route, attributes, boundaries, err := c.source.ResolveBoundaryTarget(ctx, target.meshVersionID, target.routeID, target.accessPointID, caller)
	if err != nil {
		return nil, errors.Enhanced(err).WithUserMessage("error checking boundaries")
	}
	decision := check(mesh, route, attributes, boundaries)
	if decision.Outcome != boundary.Allowed && recorder != nil {
		// A decision that can't be recorded still holds, so the failure is
		// only logged.
		if err := recorder.RecordDecision(ctx, decision); err != nil {
			log.LogAttrs(ctx, slog.LevelError, "error recording boundary decision", slog.String("decision_id", decision.ID), slog.Any("error", err))
		}
	}
	return decision, nil
}

// decideResponse is decide for the REST API: the decision, or the response
// that refuses the action.
func (c boundaryChecker) decideResponse(ctx context.Context, recorder DecisionRecorder, target boundaryTarget, caller boundary.Caller, check boundaryCheck) (*boundary.Decision, response) {
	decision, err := c.decide(ctx, recorder, target, caller, check)
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error checking boundaries", slog.Any("error", err))
		return nil, errorResponse{err}
	}
	if decision.Refused() {
		return nil, boundaryRefusalResponse{decision: decision, showRule: seesRuleNames(caller)}
	}
	return decision, nil
}

// listedIntents returns the intents, in order, for which caller may make
// request in conversation on target.
func (c boundaryChecker) listedIntents(ctx context.Context, target boundaryTarget, caller boundary.Caller, conversation boundary.Conversation, request boundary.Request, intents []string) ([]string, error) {
	mesh, route, attributes, boundaries, err := c.source.ResolveBoundaryTarget(ctx, target.meshVersionID, target.routeID, target.accessPointID, caller)
	if err != nil {
		return nil, errors.Enhanced(err).WithUserMessage("error checking boundaries")
	}
	return boundary.ListedIntents(ctx, boundaries, attributes, mesh, route, conversation, request, intents), nil
}

// decidedConversationOptions are what a conversation is created with that
// decision's modifications set: its tags, given when none set them, and
// whether it is traced, when one set that.
func decidedConversationOptions(decision *boundary.Decision, givenTags []*common.Tag) []runtime.ConversationOption {
	tags := givenTags
	if decision.Tags != nil {
		tags = decision.Tags.List()
	}
	opts := []runtime.ConversationOption{runtime.WithTags(tags)}
	if decision.Tracing != nil {
		opts = append(opts, runtime.WithTracing(*decision.Tracing))
	}
	return opts
}

// decidedRequestTags are the tags a request is created with: those decision's
// modifications made, or given when none applied.
func decidedRequestTags(decision *boundary.Decision, given []*conversation.Tag) []*conversation.Tag {
	if decision.Tags == nil {
		return given
	}
	listed := decision.Tags.List()
	tags := make([]*conversation.Tag, len(listed))
	for i, tag := range listed {
		tags[i] = &conversation.Tag{Name: tag.Name, Value: tag.Value}
	}
	return tags
}

// seesRuleNames is whether a refusal may name the boundary and rule that
// refused caller. A caller through an access point is not told how things
// are set up.
func seesRuleNames(caller boundary.Caller) bool {
	return caller.Kind != boundary.CallerAccessPoint
}

// refusalMessage is what a refused caller is told: the denying rule's
// message, or a generic one.
func refusalMessage(decision *boundary.Decision) string {
	switch {
	case decision.Message != "":
		return decision.Message
	case decision.Reason == boundary.ReasonError:
		return "a boundary could not be checked"
	default:
		return "a boundary does not allow this"
	}
}

// boundaryRefusalResponse is a 403 problem with the decision ID an admin looks
// the decision up by. Only a caller not through an access point is told the
// boundary and rule.
type boundaryRefusalResponse struct {
	decision *boundary.Decision
	showRule bool
}

func (r boundaryRefusalResponse) CanCommit() bool {
	return false
}

func (r boundaryRefusalResponse) WriteResponse(w http.ResponseWriter) {
	problem := map[string]any{
		"type":        "about:blank",
		"title":       http.StatusText(http.StatusForbidden),
		"status":      http.StatusForbidden,
		"detail":      refusalMessage(r.decision),
		"decision_id": r.decision.ID,
	}
	if r.showRule && r.decision.Rule != "" {
		problem["boundary"] = r.decision.Boundary
		problem["rule"] = r.decision.Rule
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(problem)
}

// refusalText is a refusal of caller as one line of text, for AG-UI and MCP,
// which have no place for the decision ID of its own.
func refusalText(decision *boundary.Decision, caller boundary.Caller) string {
	text := refusalMessage(decision) + " (decision " + decision.ID
	if seesRuleNames(caller) && decision.Rule != "" {
		text += ", boundary " + decision.Boundary + ", rule " + decision.Rule
	}
	return text + ")"
}

// conversationTarget is the target of a request in an existing conversation.
func conversationTarget(convo *runtime.Conversation) boundaryTarget {
	return boundaryTarget{meshVersionID: string(convo.MeshVersionID), routeID: convo.RouteID.Value(), accessPointID: convo.AccessPointID}
}

// applyBoundary returns conversation with the tags and tracing that the
// boundaries set when they allowed creating it.
func applyBoundary(conversation boundary.Conversation, decision *boundary.Decision) boundary.Conversation {
	if decision.Tags != nil {
		conversation.Tags = decision.Tags
	}
	if decision.Tracing != nil {
		conversation.Tracing = *decision.Tracing
	}
	return conversation
}

// newConversationAttributes is a conversation about to be created with
// settings, as rules see it.
func newConversationAttributes(settings *newConversationSettings) boundary.Conversation {
	return boundary.Conversation{
		Tags:       boundary.TagMap(settings.Tags),
		ExternalID: settings.ExternalID.Value(),
		Tracing:    !settings.Tracing.HasValue() || settings.Tracing.Value(),
	}
}
