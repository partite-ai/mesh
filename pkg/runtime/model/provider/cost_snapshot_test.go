package provider

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

type snapshotCost struct{ id int }

func (*snapshotCost) CalculateCost(context.Context, model.CostInput) (*model.CostBreakdown, error) {
	return nil, nil
}

type snapshotModel struct {
	model.RendersAllResourceContent
	options model.ModelOptions
}

func (*snapshotModel) CountTokens(context.Context, []model.MessagePart) (int, error) { return 0, nil }
func (*snapshotModel) HandleRequest(context.Context, *model.Request) ([]model.ModelResponsePart, error) {
	return nil, nil
}

type snapshotProvider struct{ fakeProvider }

func (p *snapshotProvider) NewModel(_ context.Context, _ *fakeConfig, _ Secrets, _ *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	return &snapshotModel{options: options}, nil
}

func TestRegistryCostProviderSnapshot(t *testing.T) {
	for _, typ := range []model.ProviderType{model.ProviderTypeAnthropic, model.ProviderTypeFireworks, model.ProviderTypeCerebras} {
		t.Run(typ.String(), func(t *testing.T) {
			r := NewRegistry()
			RegisterIn(r, &snapshotProvider{fakeProvider: fakeProvider{typ: typ}})
			build := func() *snapshotModel {
				m, err := r.NewModel(t.Context(), typ, json.RawMessage(`{"region":"r"}`), fakeSecrets, &model.ProfileConfig{Model: "m"})
				if err != nil {
					t.Fatal(err)
				}
				return m.(*traced).inner.(*snapshotModel)
			}
			standalone := build()
			a, b := &snapshotCost{id: 1}, &snapshotCost{id: 2}
			r.UseCostProvider(a)
			old := build()
			r.UseCostProvider(b)
			next := build()
			r.UseCostProvider(nil)
			if standalone.options.CostProvider != nil || old.options.CostProvider != a || next.options.CostProvider != b || build().options.CostProvider != nil {
				t.Fatal("registry changed existing model dependencies")
			}
			if old.options.ProviderType != typ || next.options.ProviderType != typ {
				t.Fatal("billing provider identity lost")
			}
		})
	}
}

func TestRegistryCostProviderConcurrent(t *testing.T) {
	r := NewRegistry()
	RegisterIn(r, &snapshotProvider{fakeProvider: fakeProvider{typ: model.ProviderTypeFireworks}})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			r.UseCostProvider(&snapshotCost{})
			m, err := r.NewModel(t.Context(), model.ProviderTypeFireworks, json.RawMessage(`{"region":"r"}`), fakeSecrets, &model.ProfileConfig{Model: "m"})
			if err != nil {
				t.Error(err)
				return
			}
			if m.(*traced).inner.(*snapshotModel).options.ProviderType != model.ProviderTypeFireworks {
				t.Error("identity lost")
			}
		})
	}
	wg.Wait()
}
