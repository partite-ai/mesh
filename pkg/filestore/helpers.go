package filestore

import (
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
