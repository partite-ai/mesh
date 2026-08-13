package particle_test

import (
	"archive/zip"
	"bytes"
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
