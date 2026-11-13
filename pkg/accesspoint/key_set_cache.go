package accesspoint

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwk"
	"golang.org/x/sync/singleflight"
)

// keySetMaxAge is how long a fetched key set is used before it is fetched
// again.
const keySetMaxAge = time.Hour

// keySetMinAge is how long a fetched key set is used even when a token names a
// key it lacks, so tokens with unknown key IDs cannot make mesh fetch on every
// request.
const keySetMinAge = time.Minute

// keySetRetryAfter is how long mesh waits after a failed fetch before it
// fetches again, so an issuer that can't be reached doesn't hold up every
// request until the fetch times out.
const keySetRetryAfter = time.Minute

// keySetMaxStaleAge is how long after it was fetched a key set is still used
// while fetching it again fails. Past it, tokens are refused until the issuer
// can be reached, so a key the issuer removed is not trusted forever.
const keySetMaxStaleAge = 24 * time.Hour

// keySetMaxBodySize is the largest key set fetched. Issuers publish a few
// keys, a few KB even with their certificates.
const keySetMaxBodySize = 128 * 1024

// keySetCacheSize is how many URLs' key sets are kept. Storing another drops
// the one stored longest ago.
const keySetCacheSize = 1000

// keySetCache holds the key sets issuers publish at their JWKS URLs. A set
// that is used is fetched again at least hourly, which stores it again; one
// stored keySetMaxStaleAge ago is no longer used, and is dropped the next time
// any set is stored.
type keySetCache struct {
	httpClient *http.Client

	// fetches lets the requests that need a URL's key set at the same time
	// share one fetch.
	fetches singleflight.Group

	mu      sync.Mutex
	entries map[string]keySetEntry
}

type keySetEntry struct {
	// set is nil until a fetch succeeds.
	set       jwk.Set
	fetchedAt time.Time

	// failedAt and err are the time and error of the last fetch, when it
	// failed.
	failedAt time.Time
	err      error

	storedAt time.Time
}

// usable returns the entry's set while it is younger than keySetMaxStaleAge,
// or else the error of the last fetch.
func (e keySetEntry) usable(now time.Time) (jwk.Set, error) {
	if e.set != nil && now.Sub(e.fetchedAt) < keySetMaxStaleAge {
		return e.set, nil
	}
	return nil, e.err
}

func newKeySetCache(httpClient *http.Client) *keySetCache {
	return &keySetCache{httpClient: httpClient, entries: map[string]keySetEntry{}}
}

// keySet returns the key set at url. A cached set is fetched again when it is
// old, or when it lacks the key kid names, which is how an issuer's new key
// is picked up.
func (c *keySetCache) keySet(ctx context.Context, url, kid string, now time.Time) (jwk.Set, error) {
	c.mu.Lock()
	entry := c.entries[url]
	c.mu.Unlock()
	if entry.set != nil {
		age := now.Sub(entry.fetchedAt)
		_, hasKey := entry.set.LookupKeyID(kid)
		if age < keySetMinAge || (age < keySetMaxAge && (kid == "" || hasKey)) {
			return entry.set, nil
		}
	}
	if !entry.failedAt.IsZero() && now.Sub(entry.failedAt) < keySetRetryAfter {
		return entry.usable(now)
	}

	// The fetch is shared, so one caller cancelling must not fail it for the
	// others. The HTTP client's timeout bounds it.
	fetched, err, _ := c.fetches.Do(url, func() (any, error) {
		return jwk.Fetch(context.WithoutCancel(ctx), url, jwk.WithHTTPClient(c.httpClient), jwk.WithMaxFetchBodySize(keySetMaxBodySize))
	})

	c.mu.Lock()
	defer c.mu.Unlock()
	entry = c.entries[url]
	if err != nil {
		entry.failedAt, entry.err = now, fmt.Errorf("%w: fetch %s: %v", ErrIssuerUnreachable, url, err)
		c.store(url, entry, now)
		return entry.usable(now)
	}
	entry = keySetEntry{set: fetched.(jwk.Set), fetchedAt: now}
	c.store(url, entry, now)
	return entry.set, nil
}

// store keeps entry for url, drops the entries stored keySetMaxStaleAge ago
// or more, and then the ones stored longest ago until no more than
// keySetCacheSize are left. c.mu must be held.
func (c *keySetCache) store(url string, entry keySetEntry, now time.Time) {
	entry.storedAt = now
	c.entries[url] = entry
	for u, e := range c.entries {
		if now.Sub(e.storedAt) >= keySetMaxStaleAge {
			delete(c.entries, u)
		}
	}
	for len(c.entries) > keySetCacheSize {
		oldest := url
		for u, e := range c.entries {
			if e.storedAt.Before(c.entries[oldest].storedAt) {
				oldest = u
			}
		}
		delete(c.entries, oldest)
	}
}
