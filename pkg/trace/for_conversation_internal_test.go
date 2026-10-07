package trace

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
)

// countingProvider counts the traces it is asked to start. Any other call
// panics, because it embeds a nil Provider.
type countingProvider struct {
	Provider
	startedTraces int
}

func (p *countingProvider) startTrace(ctx context.Context, conversationID string, meshVersionID string) (*trace.Trace, error) {
	p.startedTraces++
	return &trace.Trace{}, nil
}

type fakeConversation struct {
	conversation.Conversation
	tracingEnabled bool
}

func (c fakeConversation) TracingEnabled() bool { return c.tracingEnabled }

func TestForConversationKeepsTheProviderOnlyForATracedConversation(t *testing.T) {
	for _, tracingEnabled := range []bool{true, false} {
		provider := &countingProvider{}
		ctx := WithProvider(t.Context(), provider)

		ctx = ForConversation(ctx, fakeConversation{tracingEnabled: tracingEnabled})
		Start(ctx, "conv", "version")

		want := 0
		if tracingEnabled {
			want = 1
		}
		if provider.startedTraces != want {
			t.Fatalf("tracingEnabled=%v: started %d traces, want %d", tracingEnabled, provider.startedTraces, want)
		}
	}
}
