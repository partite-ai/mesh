// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/optional"
)

type MemoryStoreScopeCreateParams struct {
	MemoryStoreID               MemoryStoreID `modelg:"immutable"`
	Description                 optional.Optional[string]
	Kind                        MemoryStoreScopeKind `modelg:"immutable"`
	Key                         string               `modelg:"immutable"`
	Value                       string               `modelg:"immutable"`
	Match                       string
	ExtractionEnabled           bool
	ExtractionPrompt            optional.Optional[string]
	ExtractionModelProfileID    optional.Optional[ModelProfileID]
	ConsolidationEnabled        bool
	ConsolidationPrompt         optional.Optional[string]
	ConsolidationModelProfileID optional.Optional[ModelProfileID]
}

type MemoryStoreScopeUpdateParams struct {
	Description                 optional.Optional[string]
	Match                       optional.Optional[string]
	ExtractionEnabled           optional.Optional[bool]
	ExtractionPrompt            optional.Optional[string]
	ExtractionModelProfileID    optional.Optional[ModelProfileID]
	ConsolidationEnabled        optional.Optional[bool]
	ConsolidationPrompt         optional.Optional[string]
	ConsolidationModelProfileID optional.Optional[ModelProfileID]
}

func init() {
	registerModelTableInfo(
		"memory_store_scope",
		"Memory Store Scope",
		"",

		"consolidation_enabled", "Consolidation Enabled",

		"consolidation_model_profile_id", "Consolidation Model Profile Id",

		"consolidation_prompt", "Consolidation Prompt",

		"created_at", "Created At",

		"description", "Description",

		"extraction_enabled", "Extraction Enabled",

		"extraction_model_profile_id", "Extraction Model Profile Id",

		"extraction_prompt", "Extraction Prompt",

		"id", "Id",

		"key", "Key",

		"kind", "Kind",

		"match", "Match",

		"memory_store_id", "Memory Store Id",

		"updated_at", "Updated At",

		"value", "Value",
	)
}
