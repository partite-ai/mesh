package filetransfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/transfer"
	"github.com/partite-ai/mesh/pkg/workspace"
)

// ContentStoreName is the name the content store of workspace files is
// registered under.
const ContentStoreName = "workspace-file"

// copyBufferSize is how much of an upload is written to the file store at a
// time.
const copyBufferSize = 1 << 20

// fileGrant is where a workspace file is: what a grant to download it, or to
// make it, holds. It records where the file lives rather than holding it
// open, so a URL nobody ever fetches costs a grant instead of a file
// descriptor.
type fileGrant struct {
	WorkspaceID configuration.WorkspaceID `json:"workspaceID"`

	// ConversationID is empty for a globally scoped workspace and
	// required for a conversation-scoped one.
	ConversationID string `json:"conversationID,omitempty"`

	// Path locates the file within the workspace's fs.FS. It is an
	// fs.ValidPath, so it can never climb out of the workspace root.
	Path string `json:"path"`
}

// contentStore is where transfer URLs read and write workspace files.
type contentStore struct {
	db       *tx.DB
	registry *workspace.Registry
}

// NewContentStore returns the content store of workspace files, for a
// transfer.Service to register as ContentStoreName.
func NewContentStore(db *tx.DB, registry *workspace.Registry) transfer.ContentStore {
	return &contentStore{db: db, registry: registry}
}

// open opens the file or folder at filePath in the workspace of grant.
func (k *contentStore) open(ctx context.Context, grant fileGrant, filePath string) (fs.File, error) {
	// The row lookup needs a transaction; streaming does not, and holding a
	// pool connection for the length of a transfer would be a good way to
	// exhaust the pool. So the transaction covers opening the file and
	// nothing more — the fs.File outlives it.
	return tx.DoTx(ctx, k.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (fs.File, error) {
		wsp, err := k.registry.Load(ctx, grant.WorkspaceID)
		if err != nil {
			return nil, err
		}
		wsFS, err := wsp.FS(ctx, workspace.AccessContext{ConversationID: grant.ConversationID})
		if err != nil {
			return nil, err
		}
		// The file stays usable once the store is closed.
		defer wsFS.Close()
		return wsFS.Open(filePath)
	})
}

func (k *contentStore) OpenDownload(ctx context.Context, payload json.RawMessage) (*transfer.Download, error) {
	var grant fileGrant
	if err := json.Unmarshal(payload, &grant); err != nil {
		return nil, err
	}
	f, err := k.open(ctx, grant, grant.Path)
	if err != nil {
		return nil, fmt.Errorf("open workspace %v file: %w", grant.WorkspaceID, err)
	}
	// The file names itself, so a grant carries no file name of its own.
	download := transfer.NewDownload(f, f)
	if info, err := f.Stat(); err == nil {
		if name := info.Name(); name != "." {
			download.Name = name
		}
		download.Size = info.Size()
		download.ModTime = info.ModTime()
	}
	// A file store's files may be wrapped, so the seeker is found under
	// them, for ranged downloads.
	if seeker, ok := filestore.As[io.ReadSeeker](f); ok {
		download.Content = seeker
	}
	return download, nil
}

// Put makes the file, which must not exist yet. A Put that fails partway
// leaves no file behind.
func (k *contentStore) Put(ctx context.Context, payload json.RawMessage, body io.Reader) error {
	var grant fileGrant
	if err := json.Unmarshal(payload, &grant); err != nil {
		return err
	}
	dir, err := k.open(ctx, grant, path.Dir(grant.Path))
	if err != nil {
		return fmt.Errorf("open workspace %v folder: %w", grant.WorkspaceID, err)
	}
	defer dir.Close()
	name := path.Base(grant.Path)

	opener, ok := filestore.As[filestore.OpenAter](dir)
	if !ok {
		return errors.New("upload: the file store can't create files")
	}
	f, err := opener.OpenAt(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s: %w", grant.Path, transfer.ErrExists)
	}
	if err != nil {
		return err
	}
	if writer, ok := filestore.As[io.Writer](f); ok {
		_, err = io.CopyBuffer(writer, body, make([]byte, copyBufferSize))
	} else {
		err = errors.New("upload: the created file can't be written")
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		return nil
	}

	if unlinker, ok := filestore.As[filestore.UnlinkAter](dir); !ok {
		log.Error(ctx, "workspace file upload: can't remove a partly written file", "fileName", name)
	} else if removeErr := unlinker.UnlinkAt(name); removeErr != nil {
		log.Error(ctx, "workspace file upload: failed to remove a partly written file", "fileName", name, "error", removeErr)
	}
	return err
}
