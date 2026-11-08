package particle_test

import (
	"archive/zip"
	"bytes"
	"hash/crc32"
	"io/fs"
	"testing"

	"github.com/partite-ai/mesh/pkg/particle"
)

func buildZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUnpackParticle(t *testing.T) {
	raw := buildZip(t, map[string][]byte{
		"manifest.json": []byte(`{"name":"hi","version":"1.0.0"}`),
		"bundle.js":     []byte(`export default { name: "hi" }`),
	})
	fsys, err := particle.UnpackParticle(raw)
	if err != nil {
		t.Fatal(err)
	}

	got, err := fs.ReadFile(fsys, "manifest.json")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if string(got) != `{"name":"hi","version":"1.0.0"}` {
		t.Errorf("manifest mismatch: %s", got)
	}

	got, err = fs.ReadFile(fsys, "bundle.js")
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	if !bytes.Contains(got, []byte("export default")) {
		t.Error("bundle mismatch")
	}
}

func TestUnpackParticle_RejectsTraversal(t *testing.T) {
	raw := buildZip(t, map[string][]byte{
		"../escape.js": []byte("nope"),
	})
	_, err := particle.UnpackParticle(raw)
	if err == nil {
		t.Fatal("expected path-traversal rejection")
	}
}

// rawZip returns an archive of one stored entry whose header gives size as its
// uncompressed size, whatever data is.
func rawZip(t *testing.T, name string, size uint64, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateRaw(&zip.FileHeader{
		Name: name, Method: zip.Store,
		CRC32: crc32.ChecksumIEEE(data), CompressedSize64: uint64(len(data)), UncompressedSize64: size,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A header can claim any size, and reading the entry allocates that much
// up front.
func TestUnpackParticle_RejectsAHugeDeclaredSize(t *testing.T) {
	raw := rawZip(t, "manifest.json", 1<<40, []byte(`{}`))
	if _, err := particle.UnpackParticle(raw); err == nil {
		t.Fatal("an entry that claims 1 TiB was accepted")
	}
}

// The size limit depends on the zip reader refusing an entry that holds more
// than its header says.
func TestUnpackParticle_AnEntryLargerThanItsHeaderFailsToRead(t *testing.T) {
	fsys, err := particle.UnpackParticle(rawZip(t, "manifest.json", 2, []byte(`{"name":"hi"}`)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.ReadFile(fsys, "manifest.json"); err == nil {
		t.Fatal("read more than the header's size")
	}
}
