// Package boundary decides what may not be done with a mesh. A boundary is a
// YAML document of CEL rules, each of which refuses an action when it
// applies, and of modifications, which set the tags of what an action
// creates. Boundaries only take away: what a mesh's configuration grants is
// allowed unless a rule refuses it. They are attached to things such as
// meshes and access points, and a check is given the boundaries that apply to
// it. The package loads nothing: each check takes what its rules read.
package boundary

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

	// SkillProvide, ToolProvide, MemorySearchProvide and
	// ConversationHistoryProvide run for each skill, tool, memory search and
	// conversation history an agent could be provided for a step, before the
	// model is called. What they refuse isn't provided, with everything it
	// brings.
	SkillProvide               Action = "skill.provide"
	ToolProvide                Action = "tool.provide"
	MemorySearchProvide        Action = "memory_search.provide"
	ConversationHistoryProvide Action = "conversation_history.provide"

	// ToolCall runs when the model calls a tool, with the call's arguments.
	ToolCall Action = "tool.call"
)

var actions = []Action{ConversationCreate, RequestCreate, SkillProvide, ToolProvide, MemorySearchProvide, ConversationHistoryProvide, ToolCall}

// CallerKind is how someone signed in.
type CallerKind string

const (
	CallerAPIKey      CallerKind = "api_key"
	CallerUser        CallerKind = "user"
	CallerAccessPoint CallerKind = "access_point"
)

// Caller is who is calling an API.
type Caller struct {
	Kind CallerKind `json:"kind,omitempty"`

	// AccessPointID is set for a caller through an access point.
	AccessPointID string `json:"access_point_id,omitempty"`

	// Subject and Claims are those of the caller's verified token, for a
	// user or a caller through an access point.
	Subject string         `json:"subject,omitempty"`
	Claims  map[string]any `json:"claims,omitempty"`
}

type callerKey struct{}

// WithCaller makes caller the caller of the API request ctx serves.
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

// Route is a route as rules of the actions a user calls see it. A rule sees
// route as null when the caller names a mesh version directly.
type Route struct {
	ID   string `cel:"id" json:"id" doc:"The route's ID."`
	Name string `cel:"name" json:"name" doc:"The route's name."`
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

// AccessPoint is an access point as rules see it.
type AccessPoint struct {
	ID   string `cel:"id" json:"id" doc:"The access point's ID."`
	Tags Tags   `cel:"tags" json:"tags,omitempty" doc:"The access point's tags, each name's values in a list."`
}

// CallerAttributes is the caller as rules see them.
type CallerAttributes struct {
	Kind        string       `cel:"kind" json:"kind" doc:"How the caller signed in: api_key, user or access_point." values:"api_key,user,access_point"`
	AccessPoint *AccessPoint `cel:"access_point" json:"access_point,omitempty" doc:"The access point the caller came through, set only when there was one. Check with has(caller.access_point)."`
	Subject     string       `cel:"subject" json:"subject,omitempty" doc:"The subject of the caller's token, or empty for an API key."`
	Claims      JSONObject   `cel:"claims" json:"claims" doc:"The claims of the caller's token, empty for an API key. Reading a claim that isn't there is an error, so check with has(caller.claims.name) first."`
}

// NewCallerAttributes is caller as rules see them. accessPointTags are the
// tags of accessPointID, which the caller sees when they came through it.
func NewCallerAttributes(caller Caller, accessPointID string, accessPointTags []*common.Tag) CallerAttributes {
	seen := CallerAttributes{Kind: string(caller.Kind), Subject: caller.Subject, Claims: NewJSONObject(caller.Claims)}
	if caller.AccessPointID != "" {
		seen.AccessPoint = &AccessPoint{ID: caller.AccessPointID}
		if caller.AccessPointID == accessPointID {
			seen.AccessPoint.Tags = TagMap(accessPointTags)
		}
	}
	return seen
}
