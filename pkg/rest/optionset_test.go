package rest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

// A header and a body that give the same external ID keep it.
func TestMergeKeepsAnExternalIDGivenTwice(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	header := &optionSet{ExternalID: optional.Of("same")}
	body := &optionSet{ExternalID: optional.Of("same")}
	merged, resp := header.merge(r, body)
	if resp != nil {
		t.Fatalf("merge refused: %T", resp)
	}
	if merged.ExternalID.Value() != "same" {
		t.Errorf("external ID = %q, want same", merged.ExternalID.Value())
	}
}

// An external ID from the body is held to the header's rules.
func TestABodyExternalIDIsChecked(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	for _, id := range []string{"", strings.Repeat("x", maxExternalIDBytes+1), "bad-\xff"} {
		s := &optionSet{ExternalID: optional.Of(id)}
		if _, resp := s.conversationOptions(r, convdb.NotificationChannelQueries{}); resp == nil {
			t.Errorf("external ID %q was accepted", id)
		}
	}
	s := &optionSet{ExternalID: optional.Of(strings.Repeat("x", maxExternalIDBytes))}
	if _, resp := s.conversationOptions(r, convdb.NotificationChannelQueries{}); resp != nil {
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
