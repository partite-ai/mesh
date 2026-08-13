// Generated source. DO NOT EDIT
package configuration

import (
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/optional"
)

type ModelSetRuleCreateParams struct {
	ModelSetID     ModelSetID `modelg:"immutable"`
	Order          int
	Complexity     optional.Optional[model.Complexity]
	MatchTags      []*common.Tag `modelg:"converter:json"`
	ModelProfileID ModelProfileID
}

type ModelSetRuleUpdateParams struct {
	Order          optional.Optional[int]
	Complexity     optional.Optional[model.Complexity]
	MatchTags      optional.Optional[[]*common.Tag] `modelg:"converter:json"`
	ModelProfileID optional.Optional[ModelProfileID]
}

func init() {
	registerModelTableInfo(
		"model_set_rule",
		"Model Set Rule",
		"",

		"complexity", "Complexity",

		"id", "Id",

		"match_tags", "Match Tags",

		"model_profile_config", "Model Profile Config",

		"model_profile_id", "Model Profile Id",

		"model_profile_name", "Model Profile Name",

		"model_provider_config", "Model Provider Config",

		"model_provider_id", "Model Provider Id",

		"model_provider_name", "Model Provider Name",

		"model_provider_type", "Model Provider Type",

		"model_set_id", "Model Set Id",

		"order", "Order",
	)
}
