package filestore

import (
	"io/fs"
	"iter"
)

type OpenAter interface {
	OpenAt(name string, flag int, perm fs.FileMode) (fs.File, error)
}

type RemoveAter interface {
	RemoveAt(name string) error
}

type UnlinkAter interface {
	UnlinkAt(name string) error
}

type MkdirAter interface {
	MkdirAt(name string, perm fs.FileMode) error
}

type StatAter interface {
	StatAt(name string) (fs.FileInfo, error)
}

type IterateDirFile interface {
	IterateDir(after string) iter.Seq2[fs.DirEntry, error]
}
