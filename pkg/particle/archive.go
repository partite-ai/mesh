package particle

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

const maxArtifactUncompressedSize = 256 << 20

// UnpackParticle decodes a .particle artifact (a zip archive produced by
// `particle build --pack`) into an fs.FS suitable for passing to
// runtime.NewParticle.
//
// Rejects entries with absolute paths, "..", or other path-traversal
// patterns so the resulting FS view contains only intended files.
//
// Rejects an archive whose entries' sizes add up to more than
// maxArtifactUncompressedSize. A zip entry that decompresses to more than its
// size fails to read, so this limit bounds the memory that reading the whole
// artifact takes.
func UnpackParticle(artifactBytes []byte) (fs.FS, error) {
	zr, err := zip.NewReader(bytes.NewReader(artifactBytes), int64(len(artifactBytes)))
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
