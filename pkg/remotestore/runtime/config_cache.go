package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"golang.org/x/sync/singleflight"

	"github.com/partite-ai/mesh/pkg/log"
)

// configCacheSize is how many responses a ConfigCache keeps in memory.
const configCacheSize = 4096

// A ConfigCache keeps the configuration server's responses, so a mesh with
// cloud config asks it about each thing at most once per TTL, and keeps
// running on what it last got while the server can't be reached.
//
// A response the server sent is used for the TTL. After that, it is fetched
// again: in the background while the old response is still used, when stale
// while revalidate is on, and before answering otherwise. When the server
// can't be reached, the old response is used for another TTL. A response the
// server refused, such as a 404, is dropped.
//
// When it has a directory, it also keeps each response on disk, so a mesh that
// restarts while the server is down still has them. A response is read from
// disk only when the server can't be reached.
type ConfigCache struct {
	ttl                  time.Duration
	staleWhileRevalidate bool
	// dir is where responses are kept on disk, or empty to keep them only in
	// memory.
	dir string

	responses *lru.Cache[string, *cachedResponse]
	fetches   singleflight.Group
}

type cachedResponse struct {
	body []byte
	// fetchedAt is when the server was last asked for it.
	fetchedAt time.Time
}

// NewConfigCache returns a cache that uses a response for ttl. dir is where it
// keeps responses on disk, or empty to keep them only in memory.
func NewConfigCache(ttl time.Duration, staleWhileRevalidate bool, dir string) (*ConfigCache, error) {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create the configuration cache directory %q: %w", dir, err)
		}
	}
	responses, err := lru.New[string, *cachedResponse](configCacheSize)
	if err != nil {
		return nil, err
	}
	return &ConfigCache{ttl: ttl, staleWhileRevalidate: staleWhileRevalidate, dir: dir, responses: responses}, nil
}

// response returns the response for key, calling fetch when the cache has none
// to use.
func (c *ConfigCache) response(ctx context.Context, key string, fetch func(context.Context) ([]byte, error)) ([]byte, error) {
	cached, ok := c.responses.Get(key)
	if ok && time.Since(cached.fetchedAt) < c.ttl {
		return cached.body, nil
	}
	if ok && c.staleWhileRevalidate {
		refreshed := c.refresh(context.WithoutCancel(ctx), key, fetch)
		go func() {
			if result := <-refreshed; result.Err != nil {
				log.Warn(ctx, "failed to refresh cloud configuration", "error", result.Err)
			}
		}()
		return cached.body, nil
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-c.refresh(context.WithoutCancel(ctx), key, fetch):
		if result.Err != nil {
			return c.fallback(ctx, key, result.Err)
		}
		return result.Val.([]byte), nil
	}
}

// refresh fetches the response for key and keeps it. Only one refresh of a key
// runs at a time; a refresh started while another runs gets its result.
func (c *ConfigCache) refresh(ctx context.Context, key string, fetch func(context.Context) ([]byte, error)) <-chan singleflight.Result {
	return c.fetches.DoChan(key, func() (any, error) {
		cached, ok := c.responses.Peek(key)
		body, err := fetch(ctx)
		if err != nil {
			if !serverUnreachable(err) {
				c.drop(ctx, key)
			} else if ok {
				// Ask again only after another TTL.
				c.responses.Add(key, &cachedResponse{body: cached.body, fetchedAt: time.Now()})
			}
			return nil, err
		}
		c.responses.Add(key, &cachedResponse{body: body, fetchedAt: time.Now()})
		if !ok || !bytes.Equal(cached.body, body) {
			c.writeToDisk(ctx, key, body)
		}
		return body, nil
	})
}

// fallback is the response for key when fetching it failed with err: the one
// kept in memory or on disk when the server can't be reached, and err
// otherwise.
func (c *ConfigCache) fallback(ctx context.Context, key string, err error) ([]byte, error) {
	if !serverUnreachable(err) {
		return nil, err
	}
	if cached, ok := c.responses.Get(key); ok {
		log.Warn(ctx, "cloud configuration is unreachable; using the last response", "error", err)
		return cached.body, nil
	}
	body, ok := c.readFromDisk(ctx, key)
	if !ok {
		return nil, err
	}
	log.Warn(ctx, "cloud configuration is unreachable; using the response kept on disk", "error", err)
	c.responses.Add(key, &cachedResponse{body: body, fetchedAt: time.Now()})
	return body, nil
}

// serverUnreachable reports whether err means the server gave no answer,
// rather than one refusing the request.
func serverUnreachable(err error) bool {
	var status *statusError
	if !errors.As(err, &status) {
		return true
	}
	return status.code >= http.StatusInternalServerError || status.code == http.StatusTooManyRequests
}

func (c *ConfigCache) drop(ctx context.Context, key string) {
	c.responses.Remove(key)
	if c.dir == "" {
		return
	}
	if err := os.Remove(c.diskPath(key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Warn(ctx, "failed to remove cloud configuration from disk", "error", err)
	}
}

func (c *ConfigCache) diskPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:]))
}

func (c *ConfigCache) readFromDisk(ctx context.Context, key string) ([]byte, bool) {
	if c.dir == "" {
		return nil, false
	}
	body, err := os.ReadFile(c.diskPath(key))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Warn(ctx, "failed to read cloud configuration from disk", "error", err)
		}
		return nil, false
	}
	return body, true
}

// writeToDisk keeps body on disk for key. The file is written to a temporary
// name and renamed, so a reader never sees part of it.
func (c *ConfigCache) writeToDisk(ctx context.Context, key string, body []byte) {
	if c.dir == "" {
		return
	}
	path := c.diskPath(key)
	file, err := os.CreateTemp(c.dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		log.Warn(ctx, "failed to write cloud configuration to disk", "error", err)
		return
	}
	_, err = file.Write(body)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		_ = os.Remove(file.Name())
		log.Warn(ctx, "failed to write cloud configuration to disk", "error", err)
	}
}
