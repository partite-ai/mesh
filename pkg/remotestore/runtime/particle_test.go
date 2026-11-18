package runtime

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/partite-ai/mesh/pkg/artifactcache"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

func testArtifacts(t *testing.T) *artifactcache.Cache {
	t.Helper()
	cache, err := artifactcache.New(t.TempDir(), 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	return cache
}

// A particle's artifact is downloaded, with the mesh's API key, when its
// files are first opened, and read from the artifact cache after that.
func TestAParticleArtifactIsDownloadedOnce(t *testing.T) {
	manifest := `{"name":"hello","version":"1.0.0"}`
	var artifact bytes.Buffer
	zw := zip.NewWriter(&artifact)
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(artifact.Bytes())

	var downloads atomic.Int32
	loader := &RemoteParticleLoader{
		artifacts: testArtifacts(t),
		rsc: clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/remotestore/configuration/installed_particles/cip_1":
				_ = json.NewEncoder(w).Encode(remotestore.InstalledParticleInfo{ActiveArtifactID: "cpa_1"})
			case "/remotestore/configuration/particle_artifacts/cpa_1":
				_ = json.NewEncoder(w).Encode(remotestore.ParticleArtifactInfo{
					ManifestJSON: json.RawMessage(manifest), BytesSHA256: hex.EncodeToString(digest[:]),
				})
			case "/remotestore/configuration/particle_artifacts/cpa_1/bytes":
				if r.Header.Get("Authorization") != "Bearer prt_ak_KEY_secret" {
					http.Error(w, "no key", http.StatusUnauthorized)
					return
				}
				downloads.Add(1)
				w.Write(artifact.Bytes())
			default:
				http.NotFound(w, r)
			}
		}),
	}

	for run := range 2 {
		loaded, err := loader.Load(t.Context(), particle.ID("cip_1"))
		if err != nil {
			t.Fatal(err)
		}
		if loaded.ArtifactID != "cpa_1" {
			t.Errorf("the artifact ID is %q, want cpa_1", loaded.ArtifactID)
		}
		fsys, closeFiles, err := loaded.OpenFiles(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		got, err := fs.ReadFile(fsys, "manifest.json")
		closeFiles.Close()
		if err != nil || string(got) != manifest {
			t.Errorf("run %d: manifest = %q, %v", run, got, err)
		}
	}
	if got := downloads.Load(); got != 1 {
		t.Errorf("the artifact was downloaded %d times, want once", got)
	}
}
