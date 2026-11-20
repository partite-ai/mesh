package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	tracesvc "github.com/partite-ai/mesh/pkg/trace"
)

// uploadTimeout bounds one trace upload, which can be tens of megabytes.
const uploadTimeout = 5 * time.Minute

// TraceUploadClient sends trace uploads to the cloud's
// /remotestore/trace/upload.
type TraceUploadClient struct {
	rsc *remoteStoreClient
}

func NewTraceUploadClient(serverURL *url.URL, apiToken string) *TraceUploadClient {
	return &TraceUploadClient{rsc: &remoteStoreClient{baseURL: serverURL, apiToken: apiToken}}
}

var _ tracesvc.UploadSender = (*TraceUploadClient)(nil)

func (c *TraceUploadClient) SendUpload(ctx context.Context, upload *tracesvc.Upload) (*tracesvc.UploadResult, error) {
	var result tracesvc.UploadResult
	err := c.rsc.Post(ctx, requestInfo{Path: "upload", Target: &result, Timeout: uploadTimeout}, upload)
	var status *statusError
	if errors.As(err, &status) {
		switch status.code {
		case http.StatusGone:
			return nil, tracesvc.ErrTraceGone
		case http.StatusConflict:
			return nil, tracesvc.ErrSnapshotMissing
		case http.StatusRequestEntityTooLarge:
			return nil, tracesvc.ErrUploadTooLarge
		case http.StatusBadRequest:
			var refusal tracesvc.UploadRefusal
			if json.Unmarshal(status.body, &refusal) != nil {
				refusal.Message = string(status.body)
			}
			refused := fmt.Errorf("%w: %s", tracesvc.ErrInvalidUpload, refusal.Message)
			if refusal.Row != nil {
				return nil, &tracesvc.UploadRowError{Row: *refusal.Row, Err: refused}
			}
			return nil, refused
		}
	}
	if err != nil {
		return nil, fmt.Errorf("trace upload: %w", err)
	}
	return &result, nil
}
