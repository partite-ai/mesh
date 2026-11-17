// Package artifactcache keeps artifacts, such as particle artifacts and
// webhook handler code, in files on local disk, named by the SHA-256 of their
// content. An artifact never changes, so a file once written is good until it
// is evicted. The files that were used least recently are evicted to keep the
// cache under its size.
package artifactcache

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/log"
)

const partialPrefix = ".partial-"

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// A Cache is a folder of artifacts. It is safe for concurrent use. Only one
// Cache may use a folder.
type Cache struct {
	dir     string
	maxSize int64

	mu      sync.Mutex
	entries map[string]*entry
	total   int64
	// lastUse orders the entries by when they were last used.
	lastUse   uint64
	downloads map[string]*download
}

type entry struct {
	size    int64
	lastUse uint64
}

// A download is one fetch of an artifact into the cache. done is closed when
// it ends, and err is set before.
type download struct {
	done chan struct{}
	err  error
}

// New returns the cache in dir, which it makes when it doesn't exist. It keeps
// the artifacts already in dir, and deletes downloads that didn't finish.
func New(dir string, maxSize int64) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("make the artifact cache folder: %w", err)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read the artifact cache folder: %w", err)
	}
	type found struct {
		digest  string
		size    int64
		modTime time.Time
	}
	var artifacts []found
	for _, f := range files {
		if strings.HasPrefix(f.Name(), partialPrefix) {
			_ = os.Remove(filepath.Join(dir, f.Name()))
			continue
		}
		if !digestPattern.MatchString(f.Name()) || !f.Type().IsRegular() {
			continue
		}
		info, err := f.Info()
		if err != nil {
			continue
		}
		artifacts = append(artifacts, found{f.Name(), info.Size(), info.ModTime()})
	}
	// A file's modification time is when it was last used, so the order of
	// use outlives a restart.
	slices.SortFunc(artifacts, func(a, b found) int { return a.modTime.Compare(b.modTime) })

	c := &Cache{dir: dir, maxSize: maxSize, entries: map[string]*entry{}, downloads: map[string]*download{}}
	for _, a := range artifacts {
		c.lastUse++
		c.entries[a.digest] = &entry{size: a.size, lastUse: c.lastUse}
		c.total += a.size
	}
	c.mu.Lock()
	c.evict("")
	c.mu.Unlock()
	return c, nil
}

// Open returns the file holding the artifact whose content has the SHA-256
// digest, as lower case hex. When the cache doesn't hold it, fetch is called
// for its content, which is checked against digest. Callers asking for the
// same artifact at once share one fetch. The caller closes the file; it stays
// readable when it is evicted while open.
func (c *Cache) Open(ctx context.Context, digest string, fetch func(ctx context.Context) (io.ReadCloser, error)) (*os.File, error) {
	if !digestPattern.MatchString(digest) {
		return nil, fmt.Errorf("%q is not a SHA-256 digest", digest)
	}
	for {
		c.mu.Lock()
		if e, ok := c.entries[digest]; ok {
			c.lastUse++
			e.lastUse = c.lastUse
			c.mu.Unlock()
			f, err := os.Open(c.path(digest))
			if errors.Is(err, os.ErrNotExist) {
				// It was deleted from outside; fetch it again.
				c.mu.Lock()
				c.remove(digest)
				c.mu.Unlock()
				continue
			}
			if err != nil {
				return nil, err
			}
			now := time.Now()
			_ = os.Chtimes(c.path(digest), now, now)
			return f, nil
		}
		if d, ok := c.downloads[digest]; ok {
			c.mu.Unlock()
			select {
			case <-d.done:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			// A fetch that failed because its caller gave up is tried again
			// for this one.
			if d.err != nil && !errors.Is(d.err, context.Canceled) && !errors.Is(d.err, context.DeadlineExceeded) {
				return nil, d.err
			}
			continue
		}
		d := &download{done: make(chan struct{})}
		c.downloads[digest] = d
		c.mu.Unlock()

		d.err = c.download(ctx, digest, fetch)
		c.mu.Lock()
		delete(c.downloads, digest)
		c.mu.Unlock()
		close(d.done)
		if d.err != nil {
			return nil, d.err
		}
	}
}

// download writes the artifact fetch returns to the cache, through a partial
// file it renames once the content matches digest.
func (c *Cache) download(ctx context.Context, digest string, fetch func(ctx context.Context) (io.ReadCloser, error)) error {
	body, err := fetch(ctx)
	if err != nil {
		return err
	}
	defer body.Close()
	partial, err := os.CreateTemp(c.dir, partialPrefix)
	if err != nil {
		return err
	}
	defer os.Remove(partial.Name())
	hash := sha256.New()
	// An artifact larger than the cache can't be kept in it.
	size, err := io.Copy(io.MultiWriter(partial, hash), io.LimitReader(body, c.maxSize+1))
	if closeErr := partial.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("download artifact %s: %w", digest, err)
	}
	if size > c.maxSize {
		return fmt.Errorf("artifact %s is larger than the artifact cache's %d bytes", digest, c.maxSize)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != digest {
		return fmt.Errorf("artifact %s was downloaded with digest %s", digest, got)
	}
	if err := os.Rename(partial.Name(), c.path(digest)); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastUse++
	c.entries[digest] = &entry{size: size, lastUse: c.lastUse}
	c.total += size
	c.evict(digest)
	return nil
}

// evict deletes the artifacts used least recently, other than keep, until the
// cache is under its size. An artifact whose file can't be deleted, as on a
// system that doesn't delete open files, is kept for now.
func (c *Cache) evict(keep string) {
	if c.total <= c.maxSize {
		return
	}
	digests := make([]string, 0, len(c.entries))
	for digest := range c.entries {
		digests = append(digests, digest)
	}
	slices.SortFunc(digests, func(a, b string) int {
		return cmp.Compare(c.entries[a].lastUse, c.entries[b].lastUse)
	})
	for _, digest := range digests {
		if c.total <= c.maxSize {
			return
		}
		if digest == keep {
			continue
		}
		if err := os.Remove(c.path(digest)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Warn(context.Background(), "artifact cache: failed to evict an artifact", "digest", digest, "error", err)
			continue
		}
		c.remove(digest)
	}
}

func (c *Cache) remove(digest string) {
	if e, ok := c.entries[digest]; ok {
		c.total -= e.size
		delete(c.entries, digest)
	}
}

func (c *Cache) path(digest string) string {
	return filepath.Join(c.dir, digest)
}
