package transfer

import (
	"errors"
	"io"
	"net/http"
	"syscall"

	"github.com/partite-ai/mesh/pkg/log"
)

func (s *Service) serveUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	grant, store, ok := s.redeem(ctx, r.PathValue("token"), DirectionUpload)
	if !ok {
		http.NotFound(w, r)
		return
	}
	err := store.Put(ctx, grant.Payload, r.Body)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusCreated)
	case errors.Is(err, io.ErrUnexpectedEOF) || ctx.Err() != nil:
		// The client stopped sending: an HTTP/1 body ends early, and an
		// HTTP/2 stream is cancelled. It won't read an answer.
		http.Error(w, "the upload was not received in full", http.StatusBadRequest)
	case errors.Is(err, ErrExists):
		http.Error(w, "the content already exists", http.StatusConflict)
	case errors.Is(err, ErrRejected):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, syscall.EDQUOT) || errors.Is(err, syscall.ENOSPC):
		http.Error(w, "this organization has no storage left for the upload", http.StatusInsufficientStorage)
	default:
		log.Error(ctx, "upload: failed to write the content", "store", grant.Store, "error", err)
		http.Error(w, "the upload could not be written", http.StatusInternalServerError)
	}
}
