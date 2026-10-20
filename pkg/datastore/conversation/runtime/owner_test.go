package runtime_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// A conversation created with an owner is reached only by that owner. Anyone
// else, and a conversation with no owner, is not found; a caller with no owner
// reaches everything.
func TestOwnerLimitsWhichConversationsAreFound(t *testing.T) {
	cs, txDB := setupStore(t)
	ctx := context.Background()
	alice := runtime.Owner{AccessPointID: "capt_1", Issuer: "https://issuer", Subject: "alice"}
	bob := runtime.Owner{AccessPointID: "capt_1", Issuer: "https://issuer", Subject: "bob"}
	elsewhere := runtime.Owner{AccessPointID: "capt_2", Issuer: "https://issuer", Subject: "alice"}

	create := func(ctx context.Context, externalID string) *runtime.Conversation {
		t.Helper()
		convo, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
			return cs.NewConversation(ctx, "mesh", "version", runtime.WithExternalID(externalID))
		})
		if err != nil {
			t.Fatalf("NewConversation: %v", err)
		}
		return convo
	}
	owned := create(runtime.WithOwner(ctx, alice), "owned")
	unowned := create(ctx, "unowned")

	lookup := func(ctx context.Context, id, externalID string) (byID, byExternalID error) {
		t.Helper()
		_, byID = tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*runtime.Conversation, error) {
			return cs.Get(ctx, id)
		})
		_, byExternalID = tx.DoTx(ctx, txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*runtime.Conversation, error) {
			return cs.GetByExternalID(ctx, externalID)
		})
		return byID, byExternalID
	}

	for _, tc := range []struct {
		name       string
		ctx        context.Context
		convo      *runtime.Conversation
		externalID string
		found      bool
	}{
		{"owner reaches own", runtime.WithOwner(ctx, alice), owned, "owned", true},
		{"other subject", runtime.WithOwner(ctx, bob), owned, "owned", false},
		{"same subject through another access point", runtime.WithOwner(ctx, elsewhere), owned, "owned", false},
		{"owner reaches unowned", runtime.WithOwner(ctx, alice), unowned, "unowned", false},
		{"no owner reaches owned", ctx, owned, "owned", true},
		{"no owner reaches unowned", ctx, unowned, "unowned", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			byID, byExternalID := lookup(tc.ctx, tc.convo.ID(), tc.externalID)
			for _, err := range []error{byID, byExternalID} {
				if tc.found && err != nil {
					t.Errorf("err = %v, want found", err)
				}
				if !tc.found && !errors.Is(err, sql.ErrNoRows) {
					t.Errorf("err = %v, want sql.ErrNoRows", err)
				}
			}
		})
	}
}
