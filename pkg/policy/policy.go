// Package policy decides what a caller may do with a mesh. A policy is a YAML
// document of CEL rules. Policies are attached to things such as meshes and
// access points, and a check is given the sets of policies that apply to it.
// The package loads nothing: each check takes what its rules read.
package policy

import (
	"context"

	"github.com/partite-ai/mesh/pkg/datastore/common"
)

// Action is an API operation a rule applies to.
type Action string

const (
	// ConversationCreate runs when a conversation is created over REST,
	// AG-UI or MCP.
	ConversationCreate Action = "conversation.create"

	// RequestCreate runs when a request is created, including a
	// conversation's first.
	RequestCreate Action = "request.create"
)

var actions = []Action{ConversationCreate, RequestCreate}

// CallerKind is how a caller signed in.
type CallerKind string

const (
	CallerAPIKey      CallerKind = "api_key"
	CallerUser        CallerKind = "user"
	CallerAccessPoint CallerKind = "access_point"
)

// Caller is who is calling, as rules see them.
type Caller struct {
	Kind CallerKind `json:"kind"`

	// AccessPointID and AccessPointTags are set for a caller through an
	// access point.
	AccessPointID   string        `json:"access_point_id,omitempty"`
	AccessPointTags []*common.Tag `json:"access_point_tags,omitempty"`

	// Subject and Claims are the caller's verified token's, for a user or a
	// caller through an access point.
	Subject string         `json:"subject,omitempty"`
	Claims  map[string]any `json:"claims,omitempty"`
}

// SeesRuleNames is whether a refusal may name the policy and rule that
// refused the caller. A caller through an access point is not told how
// things are set up.
func (c Caller) SeesRuleNames() bool {
	return c.Kind != CallerAccessPoint
}

type callerKey struct{}

// WithCaller makes caller the caller of what runs with ctx.
func WithCaller(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, caller)
}

// CallerFromContext returns the caller set with WithCaller. A caller that
// nothing set signed in with an API key.
func CallerFromContext(ctx context.Context) Caller {
	if caller, ok := ctx.Value(callerKey{}).(Caller); ok {
		return caller
	}
	return Caller{Kind: CallerAPIKey}
}

// Mesh is a mesh version as rules see it.
type Mesh struct {
	ID           string `cel:"id" json:"id"`
	Name         string `cel:"name" json:"name"`
	Tags         Tags   `cel:"tags" json:"tags"`
	Version      int    `cel:"version" json:"version"`
	VersionLabel string `cel:"version_label" json:"version_label,omitempty"`
	Draft        bool   `cel:"draft" json:"draft"`
}

// Route is a route as rules see it. A rule sees an empty route when a
// conversation names a mesh version directly.
type Route struct {
	ID   string `cel:"id" json:"id,omitempty"`
	Name string `cel:"name" json:"name,omitempty"`
}

// Intent is the intent a request is for.
type Intent struct {
	Name string `cel:"name" json:"name"`
}

// Conversation is the conversation being created, or the one a request is
// added to.
type Conversation struct {
	Tags       Tags   `cel:"tags" json:"tags"`
	ExternalID string `cel:"external_id" json:"external_id,omitempty"`
	Tracing    bool   `cel:"tracing" json:"tracing"`
}

// Request is the request being created.
type Request struct {
	Tags Tags `cel:"tags" json:"tags"`
}

// CallerAttributes is the caller variable of a rule.
type CallerAttributes struct {
	Kind string `cel:"kind" json:"kind"`
}

// AccessPoint is the access_point variable of a rule. It is empty for a
// caller not through an access point.
type AccessPoint struct {
	ID   string `cel:"id" json:"id,omitempty"`
	Tags Tags   `cel:"tags" json:"tags,omitempty"`
}

// Input is what an action is checked against.
type Input struct {
	Action       Action       `json:"action"`
	Mesh         Mesh         `json:"mesh"`
	Route        *Route       `json:"route"`
	Intent       Intent       `json:"intent"`
	Conversation Conversation `json:"conversation"`
	Request      Request      `json:"request"`
	Caller       Caller       `json:"caller"`
}

// variables returns the values of a rule's variables for input.
func (input *Input) variables() map[string]any {
	accessPoint := AccessPoint{}
	if input.Caller.AccessPointID != "" {
		accessPoint = AccessPoint{ID: input.Caller.AccessPointID, Tags: TagMap(input.Caller.AccessPointTags)}
	}
	route := Route{}
	if input.Route != nil {
		route = *input.Route
	}
	claims := input.Caller.Claims
	if claims == nil {
		claims = map[string]any{}
	}
	return map[string]any{
		"mesh":         input.Mesh,
		"route":        route,
		"intent":       input.Intent,
		"conversation": input.Conversation,
		"request":      input.Request,
		"caller":       CallerAttributes{Kind: string(input.Caller.Kind)},
		"access_point": accessPoint,
		// The token's subject and claims are empty for an API key.
		"token": map[string]any{"subject": input.Caller.Subject, "claims": claims},
	}
}
