package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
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

// Tags from the body are held to the same rules as the tags header.
func TestBodyTagsAreChecked(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	for _, tags := range [][]*common.Tag{
		{{Name: "Slack Channel", Value: "x"}},
		{{Name: "a", Value: strings.Repeat("x", 4*1024+1)}},
		{nil},
	} {
		s := &newConversationSettings{Tags: tags}
		_, resp := s.options(r.Context(), convdb.NotificationChannelQueries{}, headerNotificationChannel)
		if problem, ok := resp.(*parameterErrorResponse); !ok || problem.parameter != "tags" {
			t.Errorf("tags %v: response %#v, want a problem with param tags", tags, resp)
		}
	}
	s := &newConversationSettings{Tags: []*common.Tag{{Name: "team", Value: "platform"}}}
	if _, resp := s.options(r.Context(), convdb.NotificationChannelQueries{}, headerNotificationChannel); resp != nil {
		t.Errorf("a valid tag was refused: %#v", resp)
	}
}

// Tags in the body of a new request are held to the same rules as the tags
// header.
func TestNewRequestBodyTagsAreChecked(t *testing.T) {
	store, db := setupConversationStore(t)
	api := NewConversationAPI(db, meshesFromIDs{}, store, nil, nil, nil)
	convo, err := tx.DoTx(t.Context(), db, &tx.Opts{}, func(ctx context.Context) (*runtime.Conversation, error) {
		return store.NewConversation(ctx, "m1", "v1")
	})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"input":{"q":"hi"},"tags":[{"name":"Slack Channel","value":"x"}]}`
	r := httptest.NewRequest(http.MethodPost, "/conversations/"+convo.ID()+"/requests", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"tags"`) {
		t.Errorf("status %d: %s; want a 400 problem with param tags", w.Code, w.Body)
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
