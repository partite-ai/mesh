package memory

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/partite-ai/mnemonic/provider/backoff"
	mnemonicmodel "github.com/partite-ai/mnemonic/provider/model"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// busyModel fails its first calls with errs, in order, and then answers.
type busyModel struct {
	errs  []error
	calls int
}

func (m *busyModel) CountTokens(context.Context, []model.MessagePart) (int, error) { return 0, nil }

func (m *busyModel) HandleRequest(context.Context, *model.Request) ([]model.ModelResponsePart, error) {
	m.calls++
	if m.calls <= len(m.errs) {
		return nil, m.errs[m.calls-1]
	}
	answer := serializable.NewMap(serializable.ObjectProperty{Key: "name", Value: serializable.VString("Odalys")})
	return []model.ModelResponsePart{model.NewStructuredOutputPart(answer)}, nil
}

func (m *busyModel) ResourceContentRenderMode(resource.Summary, model.ResourceLocation) model.ResourceContentRenderMode {
	return 0
}

// A memory model waits out a rate limit or an overloaded provider and asks
// again, and returns any other error at once.
func TestMemoryModelWaitsOutABusyProvider(t *testing.T) {
	ask := func(ctx context.Context, m *busyModel) (string, error) {
		var into struct {
			Name string `json:"name"`
		}
		_, err := backoff.Model(&mnemonicModel{model: m}).Ask(ctx, &mnemonicmodel.Request{Input: "who"}, &into)
		return into.Name, err
	}

	synctest.Test(t, func(t *testing.T) {
		busy := &busyModel{errs: []error{
			model.NewRateLimitError(errors.New("429"), time.Now().Add(10*time.Second)),
			model.NewProviderError(errors.New("overloaded")),
		}}
		start := time.Now()
		name, err := ask(t.Context(), busy)
		if err != nil {
			t.Fatalf("ask: %v", err)
		}
		if name != "Odalys" || busy.calls != 3 {
			t.Errorf("answer %q after %d calls, want Odalys after 3", name, busy.calls)
		}
		if waited := time.Since(start); waited < 10*time.Second {
			t.Errorf("waited %s, want at least the 10s the provider asked for", waited)
		}
	})

	failed := errors.New("bad request")
	broken := &busyModel{errs: []error{failed}}
	if _, err := ask(t.Context(), broken); !errors.Is(err, failed) || broken.calls != 1 {
		t.Errorf("err %v after %d calls, want the bad request after 1", err, broken.calls)
	}
}
