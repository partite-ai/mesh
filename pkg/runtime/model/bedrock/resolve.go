package bedrock

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrock/types"
	"golang.org/x/sync/singleflight"
)

const resolveCacheSize = 1024

// resolutions keeps the base model IDs of the application inference profiles
// of all providers in the process.
var resolutions = newProfileCache(resolveCacheSize)

// lookupTimeout bounds a shared lookup. The lookup runs with no cancellation
// from the callers, so that a caller that cancels does not fail the other
// callers. The timeout stops a lookup that nobody can cancel.
const lookupTimeout = 30 * time.Second

// lookups joins concurrent lookups of the same config and ARN into one call
// to AWS. The key is the cache key.
var lookups singleflight.Group

// resolve returns the base model ID of a model ID: the foundation model or the
// system profile that the model ID stands for. The base model ID decides the
// family and the Claude model rules, and the catalog and the usage record use
// it. Only an application inference profile ARN needs a call to AWS. The cache
// keeps that result for each config and ARN.
func (p bedrockProvider) resolve(ctx context.Context, c *awsCredentials, id string) (string, error) {
	if !isApplicationProfileARN(id) {
		return staticResolve(id)
	}
	key := resolutionKey(c, id)
	if m, ok := resolutions.get(key); ok {
		return m, nil
	}
	result := lookups.DoChan(string(key[:]), func() (any, error) {
		lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookupTimeout)
		defer cancel()
		m, err := p.lookUpProfile(lookupCtx, c, id)
		if err != nil {
			return nil, err
		}
		resolutions.put(key, m)
		return m, nil
	})
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("resolve application inference profile %s: %w", id, ctx.Err())
	case r := <-result:
		if r.Err != nil {
			return "", awsError(fmt.Errorf("resolve application inference profile %s: %w", id, r.Err))
		}
		return r.Val.(string), nil
	}
}

// lookUpProfile reads an application inference profile and the system
// profiles, and returns the base model ID of the profile.
func (p bedrockProvider) lookUpProfile(ctx context.Context, c *awsCredentials, arn string) (string, error) {
	client := p.controlClient(c)
	profile, err := client.GetInferenceProfile(ctx, &bedrock.GetInferenceProfileInput{InferenceProfileIdentifier: aws.String(arn)})
	if err != nil {
		return "", err
	}
	arns := modelARNs(profile.Models)
	if len(arns) == 0 {
		return "", errors.New("the profile has no models")
	}
	system, err := listProfiles(ctx, client, types.InferenceProfileTypeSystemDefined)
	if err != nil {
		return "", err
	}
	return baseModelIDFor(ctx, arn, arns, system), nil
}

// staticResolve resolves a model ID that needs no call to AWS. It rejects an
// ARN that is not an application inference profile ARN.
func staticResolve(id string) (string, error) {
	if isARN(id) {
		return "", fmt.Errorf("%s is not an application inference profile ARN; Amazon Bedrock accepts only application inference profile ARNs", id)
	}
	return id, nil
}

// resolutionKey hashes the credentials and the ARN. Each credential field
// changes the key, so a lookup with one credential never serves another.
// The key holds no plaintext secret.
func resolutionKey(c *awsCredentials, arn string) [sha256.Size]byte {
	return sha256.Sum256([]byte(strings.Join([]string{c.region, c.apiKey, c.accessKeyID, c.secretAccessKey, arn}, "\x00")))
}

// profileCache is a bounded FIFO cache of successful lookups. Entries do not
// expire, because the models of an application inference profile do not
// change.
type profileCache struct {
	mu      sync.Mutex
	entries map[[sha256.Size]byte]string
	order   [][sha256.Size]byte // a ring of keys in the order of insertion
	next    int                 // the slot in order for the next new key
}

func newProfileCache(size int) *profileCache {
	return &profileCache{
		entries: make(map[[sha256.Size]byte]string, size),
		order:   make([][sha256.Size]byte, size),
	}
}

func (c *profileCache) get(key [sha256.Size]byte) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.entries[key]
	return m, ok
}

func (c *profileCache) put(key [sha256.Size]byte, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[key]; ok {
		c.entries[key] = id
		return
	}
	if len(c.entries) == len(c.order) {
		delete(c.entries, c.order[c.next])
	}
	c.order[c.next] = key
	c.next = (c.next + 1) % len(c.order)
	c.entries[key] = id
}
