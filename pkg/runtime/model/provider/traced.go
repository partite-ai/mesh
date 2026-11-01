package provider

import (
	"context"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/trace"
)

// traced records the provider type and profile in the model trace of each
// request, so that no vendor model has to.
type traced struct {
	typ     model.ProviderType
	profile *model.ProfileConfig
	inner   model.Model
}

func (t *traced) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	return t.inner.CountTokens(ctx, input)
}

func (t *traced) ResourceContentRenderMode(summary resource.Summary, location model.ResourceLocation) model.ResourceContentRenderMode {
	return t.inner.ResourceContentRenderMode(summary, location)
}

func (t *traced) HandleRequest(ctx context.Context, req *model.Request) ([]model.ModelResponsePart, error) {
	trace.SetModelConfig(ctx, t.typ, t.profile)
	return t.inner.HandleRequest(ctx, req)
}
