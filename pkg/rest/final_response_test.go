package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

// A request still running when the wait ends answers 504 with Retry-After 0,
// so the caller polls again. The wait is the caller's wait_ms, 30 seconds without one, and never
// more than 50 seconds.
func TestTheResponseOfARunningRequestSaysPollAgainAfterTheWait(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  time.Duration
	}{
		{"", 30 * time.Second},
		{"?wait_ms=1500", 1500 * time.Millisecond},
		{"?wait_ms=600000", 50 * time.Second},
	} {
		t.Run(tc.query, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, conv, reqID := setupRunningRequest(t)
				r := httptest.NewRequest(http.MethodGet, "/"+tc.query, nil)
				r.SetPathValue("request_id", reqID)
				w := httptest.NewRecorder()
				start := time.Now()
				a.handleGetFinalResponse(r, conv).WriteResponse(w)
				if w.Code != http.StatusGatewayTimeout || w.Header().Get("Retry-After") != "0" || w.Body.Len() != 0 {
					t.Errorf("status %d, Retry-After %q, %q; want 504, 0, no body", w.Code, w.Header().Get("Retry-After"), w.Body.String())
				}
				if took := time.Since(start); took != tc.want {
					t.Errorf("waited %v, want %v", took, tc.want)
				}
			})
		})
	}
}

func TestTheResponseRefusesABadWait(t *testing.T) {
	a, conv, reqID := setupRunningRequest(t)
	for _, query := range []string{"?wait_ms=soon", "?wait_ms=-1"} {
		r := httptest.NewRequest(http.MethodGet, "/"+query, nil)
		r.SetPathValue("request_id", reqID)
		w := httptest.NewRecorder()
		a.handleGetFinalResponse(r, conv).WriteResponse(w)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "wait_ms") {
			t.Errorf("%s: status %d %s, want 400 about wait_ms", query, w.Code, w.Body.String())
		}
	}
}

// setupRunningRequest starts a request that has no outputs yet.
func setupRunningRequest(t *testing.T) (*ConversationAPI, *runtime.Conversation, string) {
	t.Helper()
	ctx := context.Background()
	cs, txDB := setupConversationStore(t)
	conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "mesh-1", "v1")
	})
	if err != nil {
		t.Fatal(err)
	}
	req, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequest, error) {
		return cs.AddRequest(ctx, conv.InternalID, serializable.VString("hi"), nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	return &ConversationAPI{db: txDB}, conv, req.ID.ExternalRepresentation()
}
