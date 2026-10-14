package webhook

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	merrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A body that doesn't fit the input is refused with what is wrong with it.
// Any other failure is the server's, and says nothing of the cause.
func TestAWebhookThatCantStartSaysWhose(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
	}{
		{
			name: "body that doesn't fit",
			err: merrors.Enhanced(errors.New("invalid input")).
				WithCategory(merrors.ErrorCategoryValidation).
				WithUserMessage(`Schema validation failed for input "ask"`),
			wantStatus: http.StatusBadRequest,
			wantBody:   "Schema validation failed",
		},
		{
			name:       "server failure",
			err:        errors.New("disk on fire"),
			wantStatus: http.StatusInternalServerError,
			wantBody:   "Error processing webhook",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"wrong":1}`))
			NewSimpleRequestHandler(1<<20).HandleRequest(w, r, func(serializable.Value) (conversation.Conversation, conversation.RequestID, error) {
				return nil, "", tc.err
			})
			if w.Code != tc.wantStatus || !strings.Contains(w.Body.String(), tc.wantBody) {
				t.Errorf("status %d %q, want %d %q", w.Code, w.Body.String(), tc.wantStatus, tc.wantBody)
			}
		})
	}
}
