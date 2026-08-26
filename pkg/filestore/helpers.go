package filestore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
)

const (
	iteratePageSize = 1024
)

func IterateDirFrom(f fs.File, after string) iter.Seq2[fs.DirEntry, error] {
	if idf, ok := f.(IterateDirFile); ok {
		return idf.IterateDir(after)
	}

	if rdf, ok := f.(fs.ReadDirFile); ok {
		seenStart := after == ""
		return func(yield func(fs.DirEntry, error) bool) {
			for {
				page, err := rdf.ReadDir(iteratePageSize)
				if err != nil {
					if err == io.EOF {
						return
					}
					yield(nil, err)
					return
				}

				for _, entry := range page {
					if !seenStart {
						if entry.Name() == after {
							seenStart = true
						}
						continue
					}

					if !yield(entry, nil) {
						return
					}
				}
			}
		}
	}

	return func(yield func(fs.DirEntry, error) bool) {
		yield(nil, fmt.Errorf("file is not a readable directory"))
	}
}

// DownloadLinkFor returns a URL that downloads f, whether or not f's
// backend knows how to make one. A file that implements DownloadLinker
// supplies its own — an S3-backed file returns a presigned URL, and the
// bytes never transit this process. Anything else falls through to
// fallback, which mints a link by whatever means the caller has: mesh
// serves the file itself from a short-lived grant.
//
// fallback is what makes this total, so callers should pass one. With a
// nil fallback and a file that can't link itself, there is nothing left
// to try and the result is ErrDownloadLinkUnavailable.
func DownloadLinkFor(ctx context.Context, f fs.File, opts DownloadLinkOptions, fallback DownloadLinkIssuer) (DownloadLink, error) {
	if dl, ok := f.(DownloadLinker); ok {
		link, err := dl.DownloadLink(ctx, opts)
		if err == nil {
			return link, nil
		}
		// A backend that declined — no presigner configured, say — still
		// has a working link available through fallback. A backend that
		// failed outright is a real problem and shouldn't be papered
		// over by quietly routing the transfer through this process.
		if !errors.Is(err, ErrDownloadLinkUnavailable) {
			return DownloadLink{}, err
		}
	}

	if fallback == nil {
		return DownloadLink{}, ErrDownloadLinkUnavailable
	}

	return fallback.IssueDownloadLink(ctx, opts)
}
