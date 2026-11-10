package filestore

import (
	"container/heap"
	"context"
	"errors"
	"io"
	"io/fs"
	"slices"
	"strings"
)

// readDirBatchSize is how many entries ReadDirPage asks a directory for at
// a time.
const readDirBatchSize = 1024

// ReadDirPage returns, in name order, the n entries of dir with the smallest
// names greater than after that keep accepts. more reports whether dir has
// further such entries. after need not name an entry that exists.
//
// A directory that can't list in name order is read in full, keeping only
// n+1 entries at a time.
func ReadDirPage(dir fs.File, after string, n int, keep func(fs.DirEntry) bool) (page []fs.DirEntry, more bool, err error) {
	if idf, ok := dir.(IterateDirFile); ok {
		for entry, err := range idf.IterateDir(after) {
			if err != nil {
				return nil, false, err
			}
			if !keep(entry) {
				continue
			}
			if len(page) == n {
				return page, true, nil
			}
			page = append(page, entry)
		}
		return page, false, nil
	}

	rdf, ok := dir.(fs.ReadDirFile)
	if !ok {
		return nil, false, errors.New("file is not a readable directory")
	}
	// smallest holds the n+1 smallest names seen so far, largest on top.
	smallest := &entriesLargestFirst{}
	for {
		batch, err := rdf.ReadDir(readDirBatchSize)
		for _, entry := range batch {
			if entry.Name() <= after || !keep(entry) {
				continue
			}
			if smallest.Len() <= n {
				heap.Push(smallest, entry)
			} else if entry.Name() < (*smallest)[0].Name() {
				(*smallest)[0] = entry
				heap.Fix(smallest, 0)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, err
		}
	}
	page = *smallest
	slices.SortFunc(page, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	if len(page) > n {
		return page[:n], true, nil
	}
	return page, false, nil
}

// entriesLargestFirst is a heap of directory entries with the largest name
// on top.
type entriesLargestFirst []fs.DirEntry

func (h entriesLargestFirst) Len() int           { return len(h) }
func (h entriesLargestFirst) Less(i, j int) bool { return h[i].Name() > h[j].Name() }
func (h entriesLargestFirst) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *entriesLargestFirst) Push(x any)        { *h = append(*h, x.(fs.DirEntry)) }
func (h *entriesLargestFirst) Pop() any {
	old := *h
	last := old[len(old)-1]
	*h = old[:len(old)-1]
	return last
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
