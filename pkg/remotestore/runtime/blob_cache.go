package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// BlobCache is a content-addressable byte store keyed by lowercase-hex
// sha256. Implementations must be safe for concurrent use.
type BlobCache interface {
	// Get returns the cached bytes for the given hash and (true, nil) on
	// hit. On miss, returns (nil, false, nil). On corruption (e.g. the
	// on-disk file's hash doesn't match its filename), the implementation
	// must treat it as a miss — return (nil, false, nil) and delete the
	// corrupt entry so a re-fetch overwrites it cleanly.
	Get(ctx context.Context, sha256Hex string) ([]byte, bool, error)

	// Put stores bytes under their hash. The caller passes the hash it
	// expects; the implementation verifies the bytes match before
	// persisting and returns an error on mismatch (callers detect upstream
	// corruption that way).
	Put(ctx context.Context, sha256Hex string, data []byte) error
}

// DiskBlobCache is a flat directory of `{hash}` files. Writes are atomic
// (temp file + rename). No eviction — admins clear the cache dir by hand
// when needed; particle artifact corpuses are small in practice (handful of
// installs per mesh) and the on-disk size mirrors what would otherwise live
// in the local SQLite in non-cloud mode.
type DiskBlobCache struct {
	dir string
}

var _ BlobCache = (*DiskBlobCache)(nil)

// NewDiskBlobCache creates (if needed) the cache directory and returns the
// handle. The directory is mkdir'd with 0700 so secret-bearing artifacts
// don't end up world-readable.
func NewDiskBlobCache(dir string) (*DiskBlobCache, error) {
	if dir == "" {
		return nil, errors.New("DiskBlobCache: empty directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create cache dir %q: %w", dir, err)
	}
	return &DiskBlobCache{dir: dir}, nil
}

var hashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validateHash(h string) error {
	if !hashRe.MatchString(h) {
		return fmt.Errorf("invalid sha256 hex %q", h)
	}
	return nil
}

func (c *DiskBlobCache) path(sha256Hex string) string {
	return filepath.Join(c.dir, sha256Hex)
}

func (c *DiskBlobCache) Get(ctx context.Context, sha256Hex string) ([]byte, bool, error) {
	if err := validateHash(sha256Hex); err != nil {
		return nil, false, err
	}
	p := c.path(sha256Hex)
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read cache entry: %w", err)
	}
	got := hashHex(data)
	if got != sha256Hex {
		// Corrupted entry — remove it and report miss so the caller
		// re-fetches. Don't surface the corruption as an error: this is a
		// recoverable, transparent self-heal.
		_ = os.Remove(p)
		return nil, false, nil
	}
	return data, true, nil
}

func (c *DiskBlobCache) Put(ctx context.Context, sha256Hex string, data []byte) error {
	if err := validateHash(sha256Hex); err != nil {
		return err
	}
	got := hashHex(data)
	if got != sha256Hex {
		return fmt.Errorf("blob cache Put: hash mismatch: claimed %s, got %s", sha256Hex, got)
	}

	tmp, err := os.CreateTemp(c.dir, ".tmp-")
	if err != nil {
		return fmt.Errorf("create tmp: %w", err)
	}
	tmpName := tmp.Name()
	// Best-effort cleanup if anything below fails.
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write tmp: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("fsync tmp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close tmp: %w", err)
	}

	// os.Rename is atomic within a single filesystem; the tmp file shares
	// the cache directory so the rename never crosses filesystems.
	if err := os.Rename(tmpName, c.path(sha256Hex)); err != nil {
		return fmt.Errorf("rename tmp: %w", err)
	}
	tmpName = "" // ownership transferred; skip the deferred Remove
	return nil
}

func hashHex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// fetchArtifactBytes resolves artifact bytes. When a cache is configured and
// the caller has a content hash, it tries the cache first; on miss it fetches
// path, verifies the hash, and writes back. Without a cache or a hash, falls
// through to a plain fetch (no verification).
func fetchArtifactBytes(ctx context.Context, rsc *remoteStoreClient, cache BlobCache, path string, sha256Hex string) ([]byte, error) {
	if cache != nil && sha256Hex != "" {
		if data, ok, err := cache.Get(ctx, sha256Hex); err != nil {
			return nil, fmt.Errorf("blob cache lookup: %w", err)
		} else if ok {
			return data, nil
		}
	}

	data, err := rsc.GetRaw(ctx, requestInfo{Path: path})
	if err != nil {
		return nil, fmt.Errorf("fetch artifact bytes: %w", err)
	}

	if sha256Hex != "" {
		got := hashHex(data)
		if got != sha256Hex {
			return nil, fmt.Errorf("%s: byte hash mismatch (claimed %s, got %s)", path, sha256Hex, got)
		}
		if cache != nil {
			// A failed write shouldn't fail the dispatch — the caller
			// already has the verified bytes in hand.
			_ = cache.Put(ctx, sha256Hex, data)
		}
	}

	return data, nil
}
