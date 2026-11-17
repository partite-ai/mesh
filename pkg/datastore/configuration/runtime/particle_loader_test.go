package runtime

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/partite-ai/mesh/pkg/artifactcache"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/blob/file"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/transfer"
	prt "github.com/partite-ai/particles/runtime"
)

// countingBackend counts the bytes read from the blobs it stores. The blobs
// open as range readers, as files do, unless inOrderOnly is set, as for S3.
type countingBackend struct {
	*file.Store
	inOrderOnly bool
	read        atomic.Int64
}

type countingReader struct {
	io.ReadCloser
	read *atomic.Int64
}

func (r countingReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.read.Add(int64(n))
	return n, err
}

type countingRangeReader struct {
	countingReader
	at io.ReaderAt
}

func (r countingRangeReader) ReadAt(p []byte, offset int64) (int, error) {
	n, err := r.at.ReadAt(p, offset)
	r.read.Add(int64(n))
	return n, err
}

func (b *countingBackend) OpenBlob(ctx context.Context, key string) (io.ReadCloser, error) {
	body, err := b.Store.OpenBlob(ctx, key)
	if err != nil {
		return nil, err
	}
	counted := countingReader{body, &b.read}
	if ranged, ok := body.(blob.RangeReader); ok && !b.inOrderOnly {
		return countingRangeReader{counted, ranged}, nil
	}
	return counted, nil
}

// storedParticle stores an artifact of a small manifest and a large file
// stored uncompressed, installs it, and returns the install and the artifact.
func storedParticle(t *testing.T, db *tx.DB, blobs *blob.Store[configuration.BlobID]) (particle.ID, []byte) {
	t.Helper()
	var artifact bytes.Buffer
	zw := zip.NewWriter(&artifact)
	manifest, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manifest.Write([]byte(`{"name":"hello","version":"1.0.0"}`)); err != nil {
		t.Fatal(err)
	}
	large, err := zw.CreateHeader(&zip.FileHeader{Name: "large.bin", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := large.Write([]byte(strings.Repeat("x", 8<<20))); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(artifact.Bytes())

	install, err := tx.DoTx(context.Background(), db, nil, func(ctx context.Context) (*configuration.InstalledParticle, error) {
		blobID, err := blobs.Put(ctx, bytes.NewReader(artifact.Bytes()), int64(artifact.Len()))
		if err != nil {
			return nil, err
		}
		stored, err := configuration.NewParticleArtifactQueries(db).CreateParticleArtifact(ctx, &configuration.ParticleArtifactCreateParams{
			Name: "hello", Version: "1.0.0", ManifestJSON: []byte(`{"name":"hello","version":"1.0.0"}`), BlobID: blobID,
			ArtifactSHA256: hex.EncodeToString(digest[:]),
		})
		if err != nil {
			return nil, err
		}
		return configuration.NewInstalledParticleQueries(db).CreateInstalledParticle(ctx, &configuration.InstalledParticleCreateParams{
			Name: "hello", ActiveArtifactID: stored.ID, AcceptedCapabilitiesJSON: []byte(`[]`),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return particle.ID(install.ID.ExternalRepresentation()), artifact.Bytes()
}

// loadIn loads a particle in a transaction of its own, as a call is prepared.
func loadIn(t *testing.T, db *tx.DB, loader *LocalParticleLoader, id particle.ID) *particle.Loaded {
	t.Helper()
	loaded, err := tx.DoTx(context.Background(), db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*particle.Loaded, error) {
		return loader.Load(ctx, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

// Without an artifact cache, a particle's files are read from its artifact a
// range at a time as they are opened, after the transaction it was loaded in
// is over. Loading it reads none of the artifact.
func TestAParticleIsReadAsItsFilesAreOpened(t *testing.T) {
	db := migratedTestDB(t)
	files, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	backend := &countingBackend{Store: files}
	blobs := blob.NewStore(db, configuration.NewBlobQueries(db), backend, 64, transfer.NewService(transfer.NewMemGrantStore()), configuration.BlobContentStoreName)
	id, artifact := storedParticle(t, db, blobs)

	backend.read.Store(0)
	loader := NewLocalParticleLoader(configuration.NewInstalledParticleQueries(db), configuration.NewParticleArtifactQueries(db), blobs, nil)
	loaded := loadIn(t, db, loader, id)
	if read := backend.read.Load(); read != 0 {
		t.Errorf("loading the particle read %d bytes", read)
	}
	fsys, closeFiles, err := loaded.OpenFiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer closeFiles.Close()
	if _, err := fs.ReadFile(fsys, "manifest.json"); err != nil {
		t.Fatalf("read the manifest: %v", err)
	}
	if read := backend.read.Load(); read > 2<<20 {
		t.Errorf("reading the manifest read %d bytes of an artifact of %d", read, len(artifact))
	}
	content, err := fs.ReadFile(fsys, "large.bin")
	if err != nil || len(content) != 8<<20 {
		t.Errorf("the large file = %d bytes, %v", len(content), err)
	}
}

// Without an artifact cache, a blob store that can only read in order can't
// run a particle.
func TestAParticleNeedsACacheWhenItCantBeReadInPlace(t *testing.T) {
	db := migratedTestDB(t)
	files, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	blobs := blob.NewStore(db, configuration.NewBlobQueries(db), &countingBackend{Store: files, inOrderOnly: true}, 64, transfer.NewService(transfer.NewMemGrantStore()), configuration.BlobContentStoreName)
	id, _ := storedParticle(t, db, blobs)

	loader := NewLocalParticleLoader(configuration.NewInstalledParticleQueries(db), configuration.NewParticleArtifactQueries(db), blobs, nil)
	if _, _, err := loadIn(t, db, loader, id).OpenFiles(t.Context()); err == nil || !strings.Contains(err.Error(), "artifact cache") {
		t.Errorf("err = %v, want the artifact cache asked for", err)
	}
}

// With an artifact cache, a particle's artifact is downloaded once, when its
// files are first opened, and later runs read it from the cache.
func TestAParticleIsDownloadedOnceIntoTheCache(t *testing.T) {
	db := migratedTestDB(t)
	files, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	backend := &countingBackend{Store: files, inOrderOnly: true}
	blobs := blob.NewStore(db, configuration.NewBlobQueries(db), backend, 64, transfer.NewService(transfer.NewMemGrantStore()), configuration.BlobContentStoreName)
	id, artifact := storedParticle(t, db, blobs)
	cache, err := artifactcache.New(t.TempDir(), 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	loader := NewLocalParticleLoader(configuration.NewInstalledParticleQueries(db), configuration.NewParticleArtifactQueries(db), blobs, cache)

	backend.read.Store(0)
	for run := range 2 {
		loaded := loadIn(t, db, loader, id)
		fsys, closeFiles, err := loaded.OpenFiles(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		content, err := fs.ReadFile(fsys, "large.bin")
		closeFiles.Close()
		if err != nil || len(content) != 8<<20 {
			t.Errorf("run %d: the large file = %d bytes, %v", run, len(content), err)
		}
	}
	if read := backend.read.Load(); read != int64(len(artifact)) {
		t.Errorf("two runs read %d bytes from the blob store, want the artifact's %d once", read, len(artifact))
	}
}

// A particle's manifest is read from its artifact's row, with no blob store.
func TestAParticlesManifestIsReadFromItsRow(t *testing.T) {
	db := migratedTestDB(t)
	files, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	blobs := blob.NewStore(db, configuration.NewBlobQueries(db), files, 64, transfer.NewService(transfer.NewMemGrantStore()), configuration.BlobContentStoreName)
	id, _ := storedParticle(t, db, blobs)

	manifests := NewLocalParticleManifests(configuration.NewInstalledParticleQueries(db), configuration.NewParticleArtifactQueries(db))
	manifest, err := tx.DoTx(context.Background(), db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*prt.Manifest, error) {
		return manifests.Manifest(ctx, id)
	})
	if err != nil || manifest == nil || manifest.Name != "hello" {
		t.Errorf("manifest = %+v, %v; want hello's", manifest, err)
	}
	missing, err := tx.DoTx(context.Background(), db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (*prt.Manifest, error) {
		return manifests.Manifest(ctx, particle.ID("bad-id"))
	})
	if err == nil && missing != nil {
		t.Errorf("a made-up install has manifest %+v", missing)
	}
}
