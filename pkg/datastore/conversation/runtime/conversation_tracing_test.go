package runtime_test

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

func TestConversationTracingIsStored(t *testing.T) {
	for name, tc := range map[string]struct {
		opts []runtime.ConversationOption
		want bool
	}{
		"default":  {nil, true},
		"disabled": {[]runtime.ConversationOption{runtime.WithTracingDisabled()}, false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			cs, txDB := setupRecordingStore(t, &fakeRecorder{})

			created, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
				return cs.NewConversation(ctx, "cmsh_one", "cmsv_one", tc.opts...)
			})
			if err != nil {
				t.Fatalf("new conversation: %v", err)
			}
			if created.TracingEnabled() != tc.want {
				t.Fatalf("created: TracingEnabled = %v, want %v", created.TracingEnabled(), tc.want)
			}

			loaded, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
				return cs.Get(ctx, created.ID())
			})
			if err != nil {
				t.Fatalf("get conversation: %v", err)
			}
			if loaded.TracingEnabled() != tc.want {
				t.Fatalf("loaded: TracingEnabled = %v, want %v", loaded.TracingEnabled(), tc.want)
			}
		})
	}
}
