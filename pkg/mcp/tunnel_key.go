package mcp

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TunnelKeyPrefix marks a relay credential, so one can be recognised in a log or
// a configuration file without being resolved.
const TunnelKeyPrefix = "prt_tk"

// legacyTunnelKeyPrefix marks the older form of a relay credential. It is still
// accepted but deprecated.
const legacyTunnelKeyPrefix = "ptk"

// TunnelKey is what a relay resolved to.
//
// A key names exactly one subscription, and a relay names nothing: there is no
// subscription parameter for mesh to validate, so there is no way for a relay to
// widen what it can reach. Bob's relay cannot poll the production subscription
// because it has nothing to ask with.
//
// Several keys may name the same subscription. Only the forward direction has to
// be single-valued, and many-to-one is what allows rotation with an overlap
// window and one credential per relay.
type TunnelKey struct {
	ID             string
	ConnectionID   string
	SubscriptionID string
	Label          string
}

// TunnelKeyStore resolves and records relay credentials.
type TunnelKeyStore interface {
	// ResolveTunnelKey returns the key a presented credential belongs to.
	//
	// It reports ErrTunnelKeyInvalid for anything it will not accept, including a
	// revoked or expired key, so a caller cannot tell a wrong secret from a
	// withdrawn one.
	ResolveTunnelKey(ctx context.Context, kid, secret string) (*TunnelKey, error)

	// IsTunnelKeyValid reports whether an already-resolved key is still usable.
	//
	// This is what the dispatch-time check uses. Mesh pushes messages down an
	// attached stream, so delivery is what leases a request: a revoked relay would
	// otherwise keep receiving tool calls and keep taking work it can no longer
	// answer. Checking by key id needs no credential, which is the point — the
	// secret was verified once, at attach.
	IsTunnelKeyValid(ctx context.Context, keyID string) (bool, error)

	// TouchTunnelKey records that a key was used. It is advisory: failing to
	// record it must not fail a request.
	TouchTunnelKey(ctx context.Context, keyID string, at time.Time) error
}

// ErrTunnelKeyInvalid reports a credential mesh will not accept.
var ErrTunnelKeyInvalid = errors.New("the tunnel key is not valid")

// ParseTunnelKey splits a presented credential into its id and secret, and
// reports whether it used the deprecated ptk_ prefix.
//
// The id travels inside the credential so a relay has one string to configure
// rather than a pair, while mesh can still look the key up before verifying the
// secret against its hash.
func ParseTunnelKey(credential string) (kid, secret string, legacy bool, err error) {
	if kid, secret, ok := parsePrefixedCredential(TunnelKeyPrefix, credential); ok {
		return kid, secret, false, nil
	}
	if kid, secret, ok := parsePrefixedCredential(legacyTunnelKeyPrefix, credential); ok {
		return kid, secret, true, nil
	}
	return "", "", false, fmt.Errorf("%w: expected %s_<id>_<secret>", ErrTunnelKeyInvalid, TunnelKeyPrefix)
}

// parsePrefixedCredential splits <prefix>_<id>_<secret>, the shape every
// credential the tunnel carries is written in.
func parsePrefixedCredential(prefix, credential string) (id, secret string, ok bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(credential), prefix+"_")
	if !ok {
		return "", "", false
	}
	// Split on the first separator only. The secret is base64url, whose
	// alphabet includes an underscore, so anything after it belongs to the
	// secret.
	id, secret, ok = strings.Cut(rest, "_")
	if !ok || id == "" || secret == "" {
		return "", "", false
	}
	return id, secret, true
}

// FormatTunnelKey renders a credential for an operator to copy. It is the only
// time the secret exists outside its hash.
func FormatTunnelKey(kid, secret string) string {
	return fmt.Sprintf("%s_%s_%s", TunnelKeyPrefix, kid, secret)
}

// GenerateTunnelKeySecret mints a secret for a new key.
func GenerateTunnelKeySecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generating a tunnel key secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
