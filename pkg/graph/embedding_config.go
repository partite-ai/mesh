package graph

import (
	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
)

func embeddingConfigFromInput(in *model.EmbeddingProfileConfigInput) *rtmodel.EmbeddingProfileConfig {
	out := &rtmodel.EmbeddingProfileConfig{
		Model:      in.Model,
		Dimensions: in.Dimensions,
	}
	if in.SendDimensions.IsSet() && in.SendDimensions.Value() != nil {
		out.SendDimensions = *in.SendDimensions.Value()
	}
	if in.TaskType.IsSet() && in.TaskType.Value() != nil {
		out.TaskType = *in.TaskType.Value()
	}
	return out
}

func embeddingConfigToGraphQL(c *rtmodel.EmbeddingProfileConfig) *model.EmbeddingProfileConfig {
	out := &model.EmbeddingProfileConfig{
		Model:          c.Model,
		Dimensions:     c.Dimensions,
		SendDimensions: c.SendDimensions,
	}
	if c.TaskType != "" {
		out.TaskType = &c.TaskType
	}
	return out
}
