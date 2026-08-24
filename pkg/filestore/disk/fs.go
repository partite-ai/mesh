package disk

import (
	"errors"
	"io"
	"io/fs"
	"os"
)

// storeFS is what Backend.Open returns. It wraps an *os.Root rooted at
// the per-store directory; all child operations resolve through that
// root.
type storeFS struct {
	root *os.Root
}

var _ fs.FS = (*storeFS)(nil)

// Open follows fs.FS semantics. "." returns a directory file for the
// store root; any other name opens the entry read-only and wraps it
// according to type.
func (s *storeFS) Open(name string) (fs.File, error) {
	if name == "." {
		f, err := s.root.Open(".")
		if err != nil {
			return nil, err
		}
		return &storeDir{root: s.root, file: f}, nil
	}
	f, err := s.root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if info.IsDir() {
		subRoot, err := s.root.OpenRoot(name)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		return &storeDir{root: subRoot, file: f}, nil
	}
	return &storeFile{f: f}, nil
}

// storeDir is an open directory file. It carries both the open *os.File
// (for fs.File + fs.ReadDirFile satisfaction) and an *os.Root scoped to
// the directory (for dirfd-relative *At operations).
type storeDir struct {
	root *os.Root
	file *os.File
}

var (
	_ fs.File        = (*storeDir)(nil)
	_ fs.ReadDirFile = (*storeDir)(nil)
)

func (d *storeDir) Stat() (fs.FileInfo, error) { return d.file.Stat() }

func (d *storeDir) Read(_ []byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.file.Name(), Err: errors.New("is a directory")}
}

func (d *storeDir) Close() error {
	fileErr := d.file.Close()
	rootErr := d.root.Close()
	if fileErr != nil {
		return fileErr
	}
	return rootErr
}

func (d *storeDir) ReadDir(n int) ([]fs.DirEntry, error) {
	return d.file.ReadDir(n)
}

// OpenAt opens an entry under this directory, dirfd-relative. If the
// result is a directory, it is wrapped as a *storeDir with its own
// scoped *os.Root so further descent stays rooted. Otherwise it is
// wrapped as a *storeFile.
func (d *storeDir) OpenAt(name string, flag int, perm fs.FileMode) (fs.File, error) {
	f, err := d.root.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if info.IsDir() {
		subRoot, rerr := d.root.OpenRoot(name)
		if rerr != nil {
			_ = f.Close()
			return nil, rerr
		}
		return &storeDir{root: subRoot, file: f}, nil
	}
	return &storeFile{f: f}, nil
}

// MkdirAt creates a single directory under this directory. Recursive
// creation isn't a WASI concept and isn't what wacogo's mapping invokes.
func (d *storeDir) MkdirAt(name string, perm fs.FileMode) error {
	return d.root.Mkdir(name, perm)
}

// UnlinkAt removes an entry. Go's *os.Root.Remove handles both files
// and empty directories, matching the WASI mapping wacogo expects.
func (d *storeDir) UnlinkAt(name string) error {
	return d.root.Remove(name)
}

// RmdirAt removes an empty directory.
func (d *storeDir) RmdirAt(name string) error {
	return d.root.Remove(name)
}

// StatAt stats an entry under this directory.
func (d *storeDir) StatAt(name string) (fs.FileInfo, error) {
	return d.root.Stat(name)
}

// Compile-time assertion that *os.File satisfies the file-side optional
// capabilities wacogo reaches for through type assertion.
var (
	_ io.Writer   = (*os.File)(nil)
	_ io.WriterAt = (*os.File)(nil)
	_ io.Seeker   = (*os.File)(nil)
	_ io.ReaderAt = (*os.File)(nil)
)
