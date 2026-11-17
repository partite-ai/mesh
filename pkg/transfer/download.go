package transfer

import (
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/partite-ai/mesh/pkg/log"
)

func (s *Service) serveDownload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	grant, store, ok := s.redeem(ctx, r.PathValue("token"), DirectionDownload)
	if !ok {
		// An expired, revoked, or invented token are all "not found":
		// telling them apart would confirm that a token once existed.
		http.NotFound(w, r)
		return
	}
	download, err := store.OpenDownload(ctx, grant.Payload)
	if err != nil {
		log.Error(ctx, "download: failed to open the content", "store", grant.Store, "error", err)
		http.NotFound(w, r)
		return
	}
	defer download.Close()

	fileName := download.Name
	if fileName == "" {
		fileName = "download"
	}
	// Serve all content as an opaque attachment. It is whatever someone
	// put there, so letting a browser sniff it into HTML and run it against
	// this origin is not a trade worth making for a nicer preview.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName}))
	w.Header().Set("Cache-Control", "private, no-store")

	// ServeContent gives conditional and ranged requests for free, which
	// is what makes a resumable download work. It needs a seeker; content
	// that can't seek gets a plain copy instead.
	if seeker, ok := download.Content.(io.ReadSeeker); ok {
		http.ServeContent(w, r, fileName, download.ModTime, seeker)
		return
	}
	if download.Size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(download.Size, 10))
	}
	if _, err := io.Copy(w, download.Content); err != nil {
		// Too late for a status code — the body is already being sent.
		log.Error(ctx, "download: failed to stream the content", "store", grant.Store, "error", err)
	}
}
