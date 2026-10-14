package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// The response of a request that failed or was cancelled is a conflict that
// says why.
func TestTheResponseOfAnEndedRequestSaysWhy(t *testing.T) {
	for _, tc := range []struct {
		typ  conversation.RequestOutputType
		data serializable.Value
		want string
	}{
		{conversation.RequestOutputTypeError, serializable.VString("the model refused"), "the model refused"},
		{conversation.RequestOutputTypeCancelled, serializable.VString("cancelled"), "request was cancelled"},
	} {
		t.Run(string(tc.typ), func(t *testing.T) {
			ctx := context.Background()
			cs, txDB := setupConversationStore(t)
			conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
				return cs.NewConversation(ctx, "mesh-1", "v1")
			})
			if err != nil {
				t.Fatal(err)
			}
			req, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequest, error) {
				req, err := cs.AddRequest(ctx, conv.InternalID, serializable.VString("hi"), nil)
				if err != nil {
					return nil, err
				}
				_, err = cs.AddRequestOutput(ctx, conv.InternalID, req.ID, optional.Optional[convdb.NotificationChannelID]{}, tc.typ, tc.data, nil, optional.Optional[convdb.ConversationRequestOutputID]{})
				return req, err
			})
			if err != nil {
				t.Fatal(err)
			}

			a := &ConversationAPI{db: txDB}
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.SetPathValue("request_id", req.ID.ExternalRepresentation())
			w := httptest.NewRecorder()
			a.handleGetFinalResponse(r, conv).WriteResponse(w)
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), tc.want) {
				t.Errorf("status %d %s, want 409 saying %q", w.Code, w.Body.String(), tc.want)
			}
		})
	}
}
