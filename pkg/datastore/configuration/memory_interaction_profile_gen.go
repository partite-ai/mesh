// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/optional"
)

type MemoryInteractionProfileCreateParams struct {
	Name                string
	Description         optional.Optional[string]
	ConversationHistory *memory.ConversationHistoryInjection `modelg:"converter:json"`
	ContextInjections   []memory.ContextInjection            `modelg:"converter:json"`
	QueryTools          []memory.QueryTool                   `modelg:"converter:json"`
	WriteTools          []memory.WriteTool                   `modelg:"converter:json"`
	AllowExpansion      bool
}

type MemoryInteractionProfileUpdateParams struct {
	Name                optional.Optional[string]
	Description         optional.Optional[string]
	ConversationHistory optional.Optional[*memory.ConversationHistoryInjection] `modelg:"converter:json"`
	ContextInjections   optional.Optional[[]memory.ContextInjection]            `modelg:"converter:json"`
	QueryTools          optional.Optional[[]memory.QueryTool]                   `modelg:"converter:json"`
	WriteTools          optional.Optional[[]memory.WriteTool]                   `modelg:"converter:json"`
	AllowExpansion      optional.Optional[bool]
}

func init() {
	registerModelTableInfo(
		"memory_interaction_profile",
		"Memory Interaction Profile",
		"",

		"allow_expansion", "Allow Expansion",

		"context_injections", "Context Injections",

		"conversation_history", "Conversation History",

		"created_at", "Created At",

		"description", "Description",

		"id", "Id",

		"name", "Name",

		"query_tools", "Query Tools",

		"updated_at", "Updated At",

		"write_tools", "Write Tools",
	)
}
