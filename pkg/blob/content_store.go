package blob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/transfer"
)

// downloadGrant names the blob a download grant reads.
type downloadGrant[ID any] struct {
	BlobID ID `json:"blobID"`
}

// uploadGrant names the pending blob an upload grant puts, and what it must
// hold.
type uploadGrant struct {
	UploadID string `json:"uploadID"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256,omitempty"`
}

// contentStore is where transfer URLs read the blobs of one Store, and put
// its pending blobs.
type contentStore[ID any] struct {
	store *Store[ID]
}

// NewContentStore returns the content store of store's blobs, for a
// transfer.Service to register under the name store was made with.
func NewContentStore[ID any](store *Store[ID]) transfer.ContentStore {
	return &contentStore[ID]{store: store}
}

func (c *contentStore[ID]) OpenDownload(ctx context.Context, payload json.RawMessage) (*transfer.Download, error) {
	var grant downloadGrant[ID]
	if err := json.Unmarshal(payload, &grant); err != nil {
		return nil, err
	}
	// The record is read in a transaction of its own; the content is read
	// once it is over, so a long download holds no connection.
	h, err := tx.DoTx(ctx, c.store.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*Handle, error) {
		return c.store.OpenHandle(ctx, grant.BlobID)
	})
	if err != nil {
		return nil, err
	}
	content, size, err := h.Open(ctx)
	if err != nil {
		return nil, err
	}
	download := transfer.NewDownload(content, content)
	download.Size = size
	return download, nil
}

func (c *contentStore[ID]) Put(ctx context.Context, payload json.RawMessage, body io.Reader) error {
	var grant uploadGrant
	if err := json.Unmarshal(payload, &grant); err != nil {
		return err
	}
	if grant.UploadID == "" {
		return errors.New("a blob upload grant names no pending blob")
	}
	target := &PendingUploadTarget{backend: c.store.backend, key: grant.UploadID, size: grant.Size}
	if grant.SHA256 != "" {
		target.sha256 = optional.Of(grant.SHA256)
	}
	err := target.Put(ctx, body)
	if errors.Is(err, ErrContentMismatch) {
		return fmt.Errorf("%w: %w", transfer.ErrRejected, err)
	}
	return err
}
