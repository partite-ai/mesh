package graph

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/99designs/gqlgen/graphql"
	prt "github.com/partite-ai/particles/runtime"

	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/particle"
)

// uploadParticleArtifactPrepared is a particle artifact read before it is
// stored: its manifest, and its SHA-256 as lowercase hex.
type uploadParticleArtifactPrepared struct {
	manifestJSON []byte
	manifest     prt.Manifest
	sha256       string
}

// prepareUploadParticleArtifact reads the artifact with no transaction open,
// since an upload from the blob store may be downloaded whole to be read.
func (r *mutationResolver) prepareUploadParticleArtifact(ctx context.Context, bytes *graphql.Upload, upload *string) (uploadParticleArtifactPrepared, error) {
	if (bytes == nil) == (upload == nil) {
		return uploadParticleArtifactPrepared{}, fmt.Errorf("give the artifact as exactly one of bytes and upload")
	}
	if upload != nil {
		content, size, err := r.blobs.PendingBlob(*upload).Open(ctx)
		if err != nil {
			return uploadParticleArtifactPrepared{}, particleUploadError(*upload, err)
		}
		defer content.Close()
		if size > particle.MaxArtifactSize {
			return uploadParticleArtifactPrepared{}, particleUploadError(*upload, blob.ErrTooLarge)
		}
		return readParticleArtifact(content, size)
	}
	if bytes.Size > particle.MaxArtifactSize {
		return uploadParticleArtifactPrepared{}, fmt.Errorf("the artifact is larger than %d bytes", particle.MaxArtifactSize)
	}
	return readParticleArtifact(bytes.File, bytes.Size)
}

// readParticleArtifact reads the manifest and the SHA-256 of a particle
// artifact of size bytes. A zip is read out of order, so content that isn't an
// io.ReaderAt, as a blob.RangeReader is, is first copied to a temporary file.
func readParticleArtifact(content io.Reader, size int64) (uploadParticleArtifactPrepared, error) {
	tarball, ok := content.(io.ReaderAt)
	if !ok {
		spooled, err := os.CreateTemp("", "particle-artifact-")
		if err != nil {
			return uploadParticleArtifactPrepared{}, err
		}
		defer os.Remove(spooled.Name())
		defer spooled.Close()
		copied, err := io.Copy(spooled, io.LimitReader(content, size+1))
		if err != nil {
			return uploadParticleArtifactPrepared{}, fmt.Errorf("read artifact: %w", err)
		}
		if copied != size {
			return uploadParticleArtifactPrepared{}, fmt.Errorf("the artifact holds %d bytes, not %d", copied, size)
		}
		tarball = spooled
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, io.NewSectionReader(tarball, 0, size)); err != nil {
		return uploadParticleArtifactPrepared{}, fmt.Errorf("read artifact: %w", err)
	}
	fsys, err := particle.UnpackParticle(tarball, size)
	if err != nil {
		return uploadParticleArtifactPrepared{}, err
	}
	manifestJSON, manifest, err := particle.ReadManifest(fsys)
	if err != nil {
		return uploadParticleArtifactPrepared{}, err
	}
	return uploadParticleArtifactPrepared{manifestJSON: manifestJSON, manifest: manifest, sha256: hex.EncodeToString(hash.Sum(nil))}, nil
}

// particleUploadError says what is wrong with the upload of a particle
// artifact uploadID names.
func particleUploadError(uploadID string, err error) error {
	switch {
	case errors.Is(err, blob.ErrNotFound):
		return fmt.Errorf("there is no upload %q, or it has expired", uploadID)
	case errors.Is(err, blob.ErrTooLarge):
		return fmt.Errorf("the artifact is larger than %d bytes", particle.MaxArtifactSize)
	}
	return fmt.Errorf("store artifact: %w", err)
}
