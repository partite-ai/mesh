package rest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

// An external ID from the body is held to the same rules as the header.
func TestABodyExternalIDIsChecked(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	for _, id := range []string{"", strings.Repeat("x", maxExternalIDBytes+1), "bad-\xff"} {
		s := &newConversationSettings{ExternalID: optional.Of(id)}
		if _, resp := s.options(r.Context(), convdb.NotificationChannelQueries{}, headerNotificationChannel); resp == nil {
			t.Errorf("external ID %q was accepted", id)
		}
	}
	s := &newConversationSettings{ExternalID: optional.Of(strings.Repeat("x", maxExternalIDBytes))}
	if _, resp := s.options(r.Context(), convdb.NotificationChannelQueries{}, headerNotificationChannel); resp != nil {
		t.Errorf("a %d-byte external ID was refused", maxExternalIDBytes)
	}
}

// A unique constraint the database reports is a conflict.
func TestADuplicateIsAConflict(t *testing.T) {
	translate := errors.DBErrorTranslator(func(string) *modelg.ModelMetadata { return nil })
	err := translate(&modelg.UniqueConstraintError{})
	w := httptest.NewRecorder()
	errorResponse{err: err}.WriteResponse(w)
	if w.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409", w.Code)
	}
}

// A notification channel that does not exist is a problem with the input the
// channel came from, so a body field is named as a body field.
func TestAMissingChannelNamesItsInput(t *testing.T) {
	_, db := setupConversationStore(t)
	ctx, _, done, err := db.TransactionCtx(t.Context(), &tx.Opts{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	r := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx)
	s := &newConversationSettings{NotificationChannel: optional.Of("no-such-channel")}
	for _, param := range []string{"notification_channel", headerNotificationChannel} {
		_, resp := s.options(r.Context(), convdb.NewNotificationChannelQueries(db), param)
		problem, ok := resp.(*parameterErrorResponse)
		if !ok || problem.parameter != param {
			t.Errorf("missing channel from %s: response %#v, want a problem with param %s", param, resp, param)
		}
	}
}
