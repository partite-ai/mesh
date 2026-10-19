package accesspoint

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v3/jwk"
)

// keySetMaxAge is how long a fetched key set is used before it is fetched
// again.
const keySetMaxAge = time.Hour

// keySetMinAge is how long a fetched key set is used even when a token names a
// key it lacks, so tokens with unknown key IDs cannot make mesh fetch on every
// request.
const keySetMinAge = time.Minute

// keySetCache holds the key sets issuers publish at their JWKS URLs.
type keySetCache struct {
	httpClient *http.Client

	mu      sync.Mutex
	entries map[string]keySetEntry
}

type keySetEntry struct {
	set       jwk.Set
	fetchedAt time.Time
}

func newKeySetCache(httpClient *http.Client) *keySetCache {
	return &keySetCache{httpClient: httpClient, entries: map[string]keySetEntry{}}
}

// keySet returns the key set at url. A cached set is fetched again when it is
// old, or when it lacks the key kid names, which is how an issuer's new key
// is picked up.
func (c *keySetCache) keySet(ctx context.Context, url, kid string, now time.Time) (jwk.Set, error) {
	c.mu.Lock()
	entry, ok := c.entries[url]
	c.mu.Unlock()
	if ok {
		age := now.Sub(entry.fetchedAt)
		_, hasKey := entry.set.LookupKeyID(kid)
		if age < keySetMinAge || (age < keySetMaxAge && (kid == "" || hasKey)) {
			return entry.set, nil
		}
	}

	set, err := jwk.Fetch(ctx, url, jwk.WithHTTPClient(c.httpClient))
	if err != nil {
		if ok {
			return entry.set, nil
		}
		return nil, err
	}
	c.mu.Lock()
	c.entries[url] = keySetEntry{set: set, fetchedAt: now}
	c.mu.Unlock()
	return set, nil
}
