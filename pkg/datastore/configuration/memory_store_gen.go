// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type MemoryStoreCreateParams struct {
	Name                       string
	Description                optional.Optional[string]
	IngestConversations        bool
	IndexConversationMessages  bool
	EmbeddingProfileID         optional.Optional[EmbeddingProfileID]
	UserNameTagKey             optional.Optional[string]
	ExtractIntervalSeconds     int
	ConsolidateIntervalSeconds int
}

type MemoryStoreUpdateParams struct {
	Name                       optional.Optional[string]
	Description                optional.Optional[string]
	IngestConversations        optional.Optional[bool]
	IndexConversationMessages  optional.Optional[bool]
	EmbeddingProfileID         optional.Optional[EmbeddingProfileID]
	UserNameTagKey             optional.Optional[string]
	ExtractIntervalSeconds     optional.Optional[int]
	ConsolidateIntervalSeconds optional.Optional[int]
}

func init() {
	registerModelTableInfo(
		"memory_store",
		"Memory Store",
		"",

		"consolidate_interval_seconds", "Consolidate Interval Seconds",

		"created_at", "Created At",

		"description", "Description",

		"embedding_profile_id", "Embedding Profile Id",

		"extract_interval_seconds", "Extract Interval Seconds",

		"id", "Id",

		"index_conversation_messages", "Index Conversation Messages",

		"ingest_conversations", "Ingest Conversations",

		"name", "Name",

		"updated_at", "Updated At",

		"user_name_tag_key", "User Name Tag Key",
	)
}
