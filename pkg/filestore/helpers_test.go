package filestore

import (
	"io"
	"io/fs"
	"iter"
	"slices"
	"testing"
	"testing/fstest"
)

// unorderedDir is a directory that returns its entries in the order given,
// two at a time.
type unorderedDir struct {
	fs.File
	entries []fs.DirEntry
}

func (d *unorderedDir) ReadDir(n int) ([]fs.DirEntry, error) {
	if len(d.entries) == 0 {
		return nil, io.EOF
	}
	batch := d.entries[:min(2, len(d.entries))]
	d.entries = d.entries[len(batch):]
	return batch, nil
}

// orderedDir is a directory that lists itself in name order from a cursor.
type orderedDir struct {
	fs.File
	entries []fs.DirEntry
}

func (d *orderedDir) IterateDir(after string) iter.Seq2[fs.DirEntry, error] {
	return func(yield func(fs.DirEntry, error) bool) {
		for _, entry := range d.entries {
			if entry.Name() > after && !yield(entry, nil) {
				return
			}
		}
	}
}

// entriesNamed returns entries with the given names; names ending in "/"
// are folders.
func entriesNamed(t *testing.T, names ...string) []fs.DirEntry {
	t.Helper()
	files := fstest.MapFS{}
	for _, name := range names {
		if len(name) > 0 && name[len(name)-1] == '/' {
			files[name[:len(name)-1]] = &fstest.MapFile{Mode: fs.ModeDir}
		} else {
			files[name] = &fstest.MapFile{}
		}
	}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]fs.DirEntry{}
	for _, entry := range entries {
		byName[entry.Name()] = entry
	}
	var ordered []fs.DirEntry
	for _, name := range names {
		if len(name) > 0 && name[len(name)-1] == '/' {
			name = name[:len(name)-1]
		}
		ordered = append(ordered, byName[name])
	}
	return ordered
}

func names(entries []fs.DirEntry) []string {
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

func keepAll(fs.DirEntry) bool { return true }

// Pages of a directory that lists in no order come back in name order, and
// a cursor whose entry was deleted still marks where the next page starts.
func TestReadDirPageOrdersAnUnorderedDirectory(t *testing.T) {
	for _, tc := range []struct {
		after    string
		wantPage []string
		wantMore bool
	}{
		{"", []string{"a", "b", "c"}, true},
		{"c", []string{"d", "e", "f"}, true},
		{"f", []string{"g"}, false},
		{"cc", []string{"d", "e", "f"}, true},
		{"g", nil, false},
	} {
		dir := &unorderedDir{entries: entriesNamed(t, "g", "a", "e", "c", "b", "f", "d")}
		page, more, err := ReadDirPage(dir, tc.after, 3, keepAll)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(names(page), tc.wantPage) || more != tc.wantMore {
			t.Errorf("after %q: got %v, more %v; want %v, more %v", tc.after, names(page), more, tc.wantPage, tc.wantMore)
		}
	}
}

// A page holds only the entries keep accepts, and more counts only those.
func TestReadDirPageKeepsOnlyAcceptedEntries(t *testing.T) {
	folders := func(entry fs.DirEntry) bool { return entry.IsDir() }
	for _, openDir := range []func() fs.File{
		func() fs.File { return &unorderedDir{entries: entriesNamed(t, "e/", "a", "d", "b/", "c/", "f")} },
		func() fs.File { return &orderedDir{entries: entriesNamed(t, "a", "b/", "c/", "d", "e/", "f")} },
	} {
		dir := openDir()
		page, more, err := ReadDirPage(dir, "", 2, folders)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(names(page), []string{"b", "c"}) || !more {
			t.Errorf("%T: got %v, more %v; want [b c], more true", dir, names(page), more)
		}
		page, more, err = ReadDirPage(openDir(), "c", 2, folders)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(names(page), []string{"e"}) || more {
			t.Errorf("%T after c: got %v, more %v; want [e], more false", dir, names(page), more)
		}
	}
}

// wrappingDir wraps another store's directory, adding RemoveAt and passing
// on the rest through Unwrap.
type wrappingDir struct {
	fs.File
	dir     fs.File
	removed []string
}

func (d *wrappingDir) Unwrap() fs.File { return d.dir }

func (d *wrappingDir) RemoveAt(name string) error {
	d.removed = append(d.removed, name)
	return nil
}

// A wrapped directory lists through what it wraps, and keeps its own
// methods first.
func TestAsFollowsUnwrap(t *testing.T) {
	dir := &wrappingDir{dir: &unorderedDir{entries: entriesNamed(t, "b", "a")}}
	page, _, err := ReadDirPage(dir, "", 10, keepAll)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(page), []string{"a", "b"}) {
		t.Errorf("listed %v, want [a b]", names(page))
	}
	rm, ok := As[interface{ RemoveAt(string) error }](dir)
	if !ok {
		t.Fatal("the wrapper's own RemoveAt wasn't found")
	}
	if err := rm.RemoveAt("a"); err != nil || !slices.Equal(dir.removed, []string{"a"}) {
		t.Errorf("RemoveAt went to %v, %v; want the wrapper", dir.removed, err)
	}
	if _, ok := As[io.Writer](dir); ok {
		t.Error("found a Writer that neither file has")
	}
}
