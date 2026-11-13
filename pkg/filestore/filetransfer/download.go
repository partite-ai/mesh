package filetransfer

import (
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/partite-ai/mesh/pkg/filestore"
	"github.com/partite-ai/mesh/pkg/log"
)

// DownloadHandler streams the file a download token grants access to.
//
// Mount it without an auth middleware in front: the token in the URL is
// the only credential the request carries, because the process fetching
// it is not the one that asked for the link.
type DownloadHandler struct {
	grants DownloadGrantStore
}

// NewDownloadHandler returns the handler and the ServeMux pattern to mount
// it under.
func NewDownloadHandler(grants DownloadGrantStore) (string, http.Handler) {
	return "GET " + DownloadMountPath + "/{" + tokenPathValue + "}", &DownloadHandler{grants: grants}
}

func (h *DownloadHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	f, ok := h.grants.RedeemDownload(ctx, r.PathValue(tokenPathValue))
	if !ok {
		// An expired, revoked, or invented token are all "not found":
		// telling them apart would confirm that a token once existed.
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	// The file names itself, so a grant carries no filename of its own.
	fileName := "download"
	modTime := time.Time{}
	size := int64(-1)
	if info, err := f.Stat(); err == nil {
		if name := info.Name(); name != "" && name != "." {
			fileName = name
		}
		modTime = info.ModTime()
		size = info.Size()
	}

	// Serve every file as an opaque attachment. These are whatever
	// someone put in the filestore, so letting a browser sniff one into
	// HTML and run it against this origin is not a trade worth making
	// for a nicer preview.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName}))
	w.Header().Set("Cache-Control", "private, no-store")

	// ServeContent gives conditional and ranged requests for free, which
	// is what makes a resumable download work. It needs a seeker; a
	// filestore whose files can't seek gets a plain copy instead.
	if seeker, ok := filestore.As[io.ReadSeeker](f); ok {
		http.ServeContent(w, r, fileName, modTime, seeker)
		return
	}

	if size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	if _, err := io.Copy(w, f); err != nil {
		// Too late for a status code — the body is already being sent.
		log.Error(ctx, "file download: failed to stream file", "fileName", fileName, "error", err)
	}
}
