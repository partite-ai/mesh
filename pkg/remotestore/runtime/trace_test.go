package runtime

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	tracesvc "github.com/partite-ai/mesh/pkg/trace"
)

// The cloud's refusal of an upload names the row it refused and why, and an
// upload too large for the cloud is ErrUploadTooLarge.
func TestTheCloudsRefusalOfAnUpload(t *testing.T) {
	refused := &TraceUploadClient{rsc: clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"message":"row 2: the role BOGUS","row":2}`))
	})}
	_, err := refused.SendUpload(context.Background(), &tracesvc.Upload{})
	var rowErr *tracesvc.UploadRowError
	if !errors.As(err, &rowErr) || rowErr.Row != 2 || !errors.Is(err, tracesvc.ErrInvalidUpload) || !strings.Contains(err.Error(), "the role BOGUS") {
		t.Errorf("a refused row = %v, want an UploadRowError for row 2 with the cloud's reason", err)
	}

	tooLarge := &TraceUploadClient{rsc: clientAgainst(t, answerStatus(http.StatusRequestEntityTooLarge))}
	if _, err := tooLarge.SendUpload(context.Background(), &tracesvc.Upload{}); !errors.Is(err, tracesvc.ErrUploadTooLarge) {
		t.Errorf("an upload too large = %v, want ErrUploadTooLarge", err)
	}
}
