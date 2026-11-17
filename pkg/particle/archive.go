package particle

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	prt "github.com/partite-ai/particles/runtime"
)

const maxArtifactUncompressedSize = 256 << 20

// MaxArtifactSize is the most a .particle artifact may hold, packed.
const MaxArtifactSize = 256 << 20

// UnpackParticle decodes a .particle artifact (a zip archive produced by
// `particle build --pack`) of size bytes, read from r, into an fs.FS suitable
// for passing to runtime.NewParticle. Each file is read from r when it is
// opened.
//
// Rejects entries with absolute paths, "..", or other path-traversal
// patterns so the resulting FS view contains only intended files.
//
// Rejects an archive whose entries' sizes add up to more than
// maxArtifactUncompressedSize. A zip entry that decompresses to more than its
// size fails to read, so this limit bounds the memory that reading the whole
// artifact takes.
func UnpackParticle(r io.ReaderAt, size int64) (fs.FS, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("zip reader: %w", err)
	}
	var total uint64
	for _, f := range zr.File {
		clean := path.Clean(f.Name)
		if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
			return nil, fmt.Errorf("artifact contains unsafe path %q", f.Name)
		}
		if f.UncompressedSize64 > maxArtifactUncompressedSize-total {
			return nil, fmt.Errorf("artifact is larger than %d bytes uncompressed", uint64(maxArtifactUncompressedSize))
		}
		total += f.UncompressedSize64
	}
	return zr, nil
}

// maxManifestBytes bounds a manifest, which is stored with its artifact and
// read again each time the particle's tools are listed.
const maxManifestBytes = 1 << 20

// ReadManifest reads the manifest.json of an unpacked artifact, as its bytes
// and as a manifest. It refuses a manifest larger than maxManifestBytes,
// judged by its size in the archive before it is read, and a tool list over
// the limits of externaltool.ToolListCheck.
func ReadManifest(fsys fs.FS) ([]byte, prt.Manifest, error) {
	info, err := fs.Stat(fsys, "manifest.json")
	if err != nil {
		return nil, prt.Manifest{}, fmt.Errorf("read manifest: %w", err)
	}
	if info.Size() > maxManifestBytes {
		return nil, prt.Manifest{}, fmt.Errorf("the manifest is larger than %d bytes", maxManifestBytes)
	}
	raw, err := fs.ReadFile(fsys, "manifest.json")
	if err != nil {
		return nil, prt.Manifest{}, fmt.Errorf("read manifest: %w", err)
	}
	manifest, err := prt.ParseManifest(bytes.NewReader(raw))
	if err != nil {
		return nil, prt.Manifest{}, fmt.Errorf("manifest: %w", err)
	}
	var check externaltool.ToolListCheck
	for _, tool := range manifest.Tools {
		if err := check.Add(tool.Name, len(tool.Name)+len(tool.Description)+len(tool.InputSchema)+len(tool.OutputSchema)); err != nil {
			return nil, prt.Manifest{}, fmt.Errorf("manifest: %w", err)
		}
	}
	return raw, manifest, nil
}
