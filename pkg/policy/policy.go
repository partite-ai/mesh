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
	ID           string `cel:"id" json:"id" doc:"The mesh's ID."`
	Name         string `cel:"name" json:"name" doc:"The mesh's name."`
	Tags         Tags   `cel:"tags" json:"tags" doc:"The mesh's tags, each name's values in a list."`
	Version      int    `cel:"version" json:"version" doc:"The mesh version's number."`
	VersionLabel string `cel:"version_label" json:"version_label,omitempty" doc:"The mesh version's label, or empty."`
	Draft        bool   `cel:"draft" json:"draft" doc:"Whether the version is the mesh's draft."`
}

// Route is a route as rules see it. A rule sees an empty route when a
// conversation names a mesh version directly.
type Route struct {
	ID   string `cel:"id" json:"id,omitempty" doc:"The route's ID, or empty when the conversation names a mesh version directly."`
	Name string `cel:"name" json:"name,omitempty" doc:"The route's name, or empty when the conversation names a mesh version directly."`
}

// Intent is the intent a request is for.
type Intent struct {
	Name string `cel:"name" json:"name" doc:"The intent's name."`
}

// Conversation is the conversation being created, or the one a request is
// added to.
type Conversation struct {
	Tags       Tags   `cel:"tags" json:"tags" doc:"The conversation's tags, each name's values in a list."`
	ExternalID string `cel:"external_id" json:"external_id,omitempty" doc:"The conversation's external ID, such as an AG-UI thread ID, or empty."`
	Tracing    bool   `cel:"tracing" json:"tracing" doc:"Whether the conversation is traced."`
}

// Request is the request being created.
type Request struct {
	Tags Tags `cel:"tags" json:"tags" doc:"The request's tags, each name's values in a list."`
}

// CallerAttributes is the caller variable of a rule.
type CallerAttributes struct {
	Kind string `cel:"kind" json:"kind" doc:"How the caller signed in: api_key, user or access_point."`
}

// AccessPoint is the access_point variable of a rule. It is empty for a
// caller not through an access point.
type AccessPoint struct {
	ID   string `cel:"id" json:"id,omitempty" doc:"The access point's ID, or empty for a caller not through one."`
	Tags Tags   `cel:"tags" json:"tags,omitempty" doc:"The access point's tags, each name's values in a list."`
}

// callerVariables are the variables every action's when reads about caller.
func callerVariables(caller Caller) map[string]any {
	accessPoint := AccessPoint{}
	if caller.AccessPointID != "" {
		accessPoint = AccessPoint{ID: caller.AccessPointID, Tags: TagMap(caller.AccessPointTags)}
	}
	claims := caller.Claims
	if claims == nil {
		claims = map[string]any{}
	}
	return map[string]any{
		"caller":       CallerAttributes{Kind: string(caller.Kind)},
		"access_point": accessPoint,
		// The token's subject and claims are empty for an API key.
		"token": map[string]any{"subject": caller.Subject, "claims": claims},
	}
}

// routeVariable is the route variable for route, which is empty when a
// conversation names a mesh version directly.
func routeVariable(route *Route) Route {
	if route == nil {
		return Route{}
	}
	return *route
}
