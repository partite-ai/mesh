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
var _ fs.StatFS = (*storeFS)(nil)

// Open follows fs.FS semantics. "." returns a directory file for the
// store root; any other name opens the entry read-only and wraps it
// according to type.
func (s *storeFS) Open(name string) (fs.File, error) {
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
		return &storeDir{root: subRoot, f: f}, nil
	}
	return &storeFile{f: f}, nil
}

func (s *storeFS) Stat(name string) (fs.FileInfo, error) {
	return s.root.Stat(name)
}

func (s *storeFS) Close() error {
	return s.root.Close()
}

// storeDir is an open directory file. It carries both the open *os.File
// (for fs.File + fs.ReadDirFile satisfaction) and an *os.Root scoped to
// the directory (for dirfd-relative *At operations).
type storeDir struct {
	root *os.Root
	f    *os.File
}

var (
	_ fs.File        = (*storeDir)(nil)
	_ fs.ReadDirFile = (*storeDir)(nil)
)

func (d *storeDir) Stat() (fs.FileInfo, error) { return d.f.Stat() }

func (d *storeDir) Read(_ []byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.f.Name(), Err: errors.New("is a directory")}
}

func (d *storeDir) Close() error {
	rerr := d.root.Close()
	ferr := d.f.Close()
	return errors.Join(rerr, ferr)
}

func (d *storeDir) ReadDir(n int) ([]fs.DirEntry, error) {
	return d.f.ReadDir(n)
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
		return &storeDir{root: subRoot, f: f}, nil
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
	fi, err := d.root.Stat(name)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return &fs.PathError{Op: "rmdir", Path: name, Err: errors.New("is a directory")}
	}
	return d.root.Remove(name)
}

// RmdirAt removes an empty directory.
func (d *storeDir) RmdirAt(name string) error {
	fi, err := d.root.Stat(name)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return &fs.PathError{Op: "rmdir", Path: name, Err: errors.New("is a not directory")}
	}
	return d.root.Remove(name)
}

func (d *storeDir) RemoveAt(name string) error {
	return d.root.RemoveAll(name)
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
