package disk

import (
	"io/fs"
	"os"
	"time"
)

// storeFile wraps an *os.File for a regular file. It forwards the
// methods wacogo's optional-capability type assertions reach for.
// It deliberately does not embed *os.File so the underlying Fd() is
// not exposed — that would let WASI link/rename across mounts.
type storeFile struct {
	f *os.File
}

var _ fs.File = (*storeFile)(nil)

func (sf *storeFile) Stat() (fs.FileInfo, error)             { return sf.f.Stat() }
func (sf *storeFile) Read(p []byte) (int, error)             { return sf.f.Read(p) }
func (sf *storeFile) Close() error                           { return sf.f.Close() }
func (sf *storeFile) Write(p []byte) (int, error)            { return sf.f.Write(p) }
func (sf *storeFile) WriteAt(p []byte, o int64) (int, error) { return sf.f.WriteAt(p, o) }
func (sf *storeFile) ReadAt(p []byte, o int64) (int, error)  { return sf.f.ReadAt(p, o) }
func (sf *storeFile) Seek(offset int64, whence int) (int64, error) {
	return sf.f.Seek(offset, whence)
}
func (sf *storeFile) Sync() error                  { return sf.f.Sync() }
func (sf *storeFile) Truncate(size int64) error    { return sf.f.Truncate(size) }
func (sf *storeFile) Chtimes(a, m time.Time) error { return os.Chtimes(sf.f.Name(), a, m) }
