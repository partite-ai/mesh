package filetransfer

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"syscall"

	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/log"
)

// copyBufferSize is how much of a body is written to the store at a time.
const copyBufferSize = 1 << 20

// UploadHandler writes the body of a PUT to the file its token grants. The
// file must not exist yet. An upload that fails partway leaves no file
// behind.
//
// Mount it without an auth middleware in front: the token in the URL is the
// only credential the request carries.
type UploadHandler struct {
	grants UploadGrantStore
}

// NewUploadHandler returns the handler and the ServeMux pattern to mount it
// under. The body may have a length or be chunked; an upload is bounded
// only by what the file store accepts.
func NewUploadHandler(grants UploadGrantStore) (string, http.Handler) {
	return "PUT " + UploadMountPath + "/{" + tokenPathValue + "}", &UploadHandler{grants: grants}
}

func (h *UploadHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	dir, name, ok := h.grants.RedeemUpload(ctx, r.PathValue(tokenPathValue))
	if !ok {
		http.NotFound(w, r)
		return
	}
	defer dir.Close()

	opener, ok := filestore.As[filestore.OpenAter](dir)
	if !ok {
		log.Error(ctx, "file upload: the file store can't create files")
		http.Error(w, "this file store can't create files", http.StatusInternalServerError)
		return
	}
	f, err := opener.OpenAt(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if errors.Is(err, fs.ErrExist) {
		http.Error(w, "a file with this name already exists", http.StatusConflict)
		return
	}
	if err != nil {
		log.Error(ctx, "file upload: failed to create the file", "fileName", name, "error", err)
		http.Error(w, "the file could not be created", http.StatusInternalServerError)
		return
	}

	body := &bodyReader{body: r.Body}
	if writer, ok := filestore.As[io.Writer](f); ok {
		_, err = io.CopyBuffer(writer, body, make([]byte, copyBufferSize))
	} else {
		err = errors.New("upload: the created file can't be written")
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		w.WriteHeader(http.StatusCreated)
		return
	}

	if unlinker, ok := filestore.As[filestore.UnlinkAter](dir); !ok {
		log.Error(ctx, "file upload: can't remove a partly written file", "fileName", name)
	} else if removeErr := unlinker.UnlinkAt(name); removeErr != nil {
		log.Error(ctx, "file upload: failed to remove a partly written file", "fileName", name, "error", removeErr)
	}

	switch {
	case body.err != nil:
		// The client stopped sending; it won't read an answer.
		http.Error(w, "the upload was not received in full", http.StatusBadRequest)
	case errors.Is(err, syscall.EDQUOT) || errors.Is(err, syscall.ENOSPC):
		http.Error(w, "this organization has no storage left for the file", http.StatusInsufficientStorage)
	default:
		log.Error(ctx, "file upload: failed to write the file", "fileName", name, "error", err)
		http.Error(w, "the file could not be written", http.StatusInternalServerError)
	}
}

// bodyReader keeps the error reading a request body failed with, so a
// client that stops sending can be told apart from a store that stops
// writing.
type bodyReader struct {
	body io.Reader
	err  error
}

func (b *bodyReader) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		b.err = err
	}
	return n, err
}
