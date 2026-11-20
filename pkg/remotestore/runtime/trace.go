package runtime

import (
	"context"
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
		case http.StatusBadRequest:
			return nil, fmt.Errorf("%w: %v", tracesvc.ErrInvalidUpload, err)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("trace upload: %w", err)
	}
	return &result, nil
}
