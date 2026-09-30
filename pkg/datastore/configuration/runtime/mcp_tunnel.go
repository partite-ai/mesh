package runtime

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/pwhash"
	"github.com/partite-ai/optional"
)

// McpTunnelStore reads a connection's subscriptions and resolves relay
// credentials.
type McpTunnelStore struct {
	db                  *tx.DB
	subscriptionQueries configuration.McpConnectionSubscriptionQueries
	tunnelKeyQueries    configuration.McpConnectionTunnelKeyQueries
}

var _ mcp.SubscriptionStore = (*McpTunnelStore)(nil)
var _ mcp.TunnelKeyStore = (*McpTunnelStore)(nil)

func NewMcpTunnelStore(db *tx.DB) *McpTunnelStore {
	return &McpTunnelStore{
		db:                  db,
		subscriptionQueries: configuration.NewMcpConnectionSubscriptionQueries(db),
		tunnelKeyQueries:    configuration.NewMcpConnectionTunnelKeyQueries(db),
	}
}

func (s *McpTunnelStore) GetSubscriptions(ctx context.Context, connectionID string) ([]*mcp.Subscription, error) {
	id, err := common.ParseID[configuration.McpConnection](connectionID)
	if err != nil {
		return nil, err
	}

	ctx, _, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer done()

	stored, err := s.subscriptionQueries.FindMcpConnectionSubscriptions(ctx, id)
	if err != nil {
		return nil, err
	}

	out := make([]*mcp.Subscription, 0, len(stored))
	for _, sub := range stored {
		out = append(out, subscriptionFromStored(sub))
	}
	return out, nil
}

func subscriptionFromStored(sub *configuration.McpConnectionSubscription) *mcp.Subscription {
	criteria := make([]mcp.Tag, 0, len(sub.Criteria))
	for _, c := range sub.Criteria {
		criteria = append(criteria, mcp.Tag{Name: c.Name, Value: c.Value})
	}
	return &mcp.Subscription{
		ID:       sub.ID.ExternalRepresentation(),
		Name:     sub.Name,
		Criteria: criteria,
	}
}

// ResolveTunnelKey looks a credential up by its id and verifies its secret.
func (s *McpTunnelStore) ResolveTunnelKey(ctx context.Context, kid, secret string) (*mcp.TunnelKey, error) {
	ctx, _, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer done()

	stored, err := s.tunnelKeyQueries.GetMcpConnectionTunnelKeyByKid(ctx, kid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, mcp.ErrTunnelKeyInvalid
		}
		return nil, err
	}

	// A revoked, expired or wrong credential all answer the same, so a caller
	// cannot tell them apart.
	if stored.RevokedAt.HasValue() {
		return nil, mcp.ErrTunnelKeyInvalid
	}
	if stored.ExpiresAt.HasValue() && stored.ExpiresAt.Value().Before(time.Now()) {
		return nil, mcp.ErrTunnelKeyInvalid
	}

	if _, err := pwhash.VerifyHash([]byte(secret), stored.SecretHash, pwhash.CredentialTypeAPIKey); err != nil {
		return nil, mcp.ErrTunnelKeyInvalid
	}

	return &mcp.TunnelKey{
		ID:             stored.ID.ExternalRepresentation(),
		ConnectionID:   stored.ConnectionID.ExternalRepresentation(),
		SubscriptionID: stored.SubscriptionID.ExternalRepresentation(),
		Label:          stored.Label,
	}, nil
}

// IsTunnelKeyValid reports whether an already-resolved key is still usable, for
// the dispatch-time revocation check. It needs no credential: the secret was
// verified once, when the relay attached.
func (s *McpTunnelStore) IsTunnelKeyValid(ctx context.Context, keyID string) (bool, error) {
	id, err := common.ParseID[configuration.McpConnectionTunnelKey](keyID)
	if err != nil {
		return false, err
	}

	ctx, _, done, err := s.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer done()

	stored, err := s.tunnelKeyQueries.GetMcpConnectionTunnelKey(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if stored.RevokedAt.HasValue() {
		return false, nil
	}
	if stored.ExpiresAt.HasValue() && stored.ExpiresAt.Value().Before(time.Now()) {
		return false, nil
	}
	return true, nil
}

func (s *McpTunnelStore) TouchTunnelKey(ctx context.Context, keyID string, at time.Time) error {
	id, err := common.ParseID[configuration.McpConnectionTunnelKey](keyID)
	if err != nil {
		return err
	}

	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	if err := s.tunnelKeyQueries.TouchMcpConnectionTunnelKey(ctx, id, at); err != nil {
		return err
	}
	return commit()
}

// newTunnelKeyID mints the public half of a credential.
func newTunnelKeyID() (string, error) {
	var raw [10]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generating a tunnel key id: %w", err)
	}
	return base32.NewEncoding("1234567890ABCDEFGHJKMNPQRSTVWXYZ").EncodeToString(raw[:]), nil
}

// CreateTunnelKey mints a credential and returns it in the only form it will ever
// take outside its hash.
//
// An absent subscription creates the key unattached: it exists and its secret is
// returned, but it authenticates nothing until a subscription takes it. That is
// what lets a key be minted before the subscription it will serve has been saved.
func (s *McpTunnelStore) CreateTunnelKey(
	ctx context.Context,
	subscriptionID optional.Optional[configuration.McpConnectionSubscriptionID],
	label string,
	expiresAt optional.Optional[time.Time],
) (*configuration.McpConnectionTunnelKey, string, error) {
	secret, err := mcp.GenerateTunnelKeySecret()
	if err != nil {
		return nil, "", err
	}
	hash, err := pwhash.GenerateHash([]byte(secret), pwhash.CredentialTypeAPIKey)
	if err != nil {
		return nil, "", fmt.Errorf("hashing the tunnel key secret: %w", err)
	}

	// The key id is minted before the row so it can travel inside the credential,
	// letting a relay carry one string rather than an id and a secret. It uses the
	// same alphabet as an API key id: unambiguous when read aloud or retyped.
	kid, err := newTunnelKeyID()
	if err != nil {
		return nil, "", err
	}

	created, err := s.tunnelKeyQueries.CreateMcpConnectionTunnelKey(ctx, subscriptionID, label, kid, hash, expiresAt)
	if err != nil {
		return nil, "", err
	}
	return created, mcp.FormatTunnelKey(kid, secret), nil
}

// AttachTunnelKeys claims unattached keys for a subscription.
//
// A key that is already attached, revoked or unknown is refused rather than
// silently skipped: the caller named it, so a mistake should say so instead of
// producing a subscription with fewer credentials than asked for.
func (s *McpTunnelStore) AttachTunnelKeys(
	ctx context.Context,
	subscriptionID configuration.McpConnectionSubscriptionID,
	keyIDs []configuration.McpConnectionTunnelKeyID,
) error {
	for _, keyID := range keyIDs {
		if _, err := s.tunnelKeyQueries.AttachMcpConnectionTunnelKey(ctx, keyID, subscriptionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("tunnel key %s is not available to attach: it is unknown, or another subscription already holds it",
					keyID.ExternalRepresentation())
			}
			return err
		}
	}
	return nil
}

// UnattachedTunnelKeyTTL is how long a key nothing has claimed is kept.
//
// A key is minted when the operator asks for it, so its secret can be shown then.
// If the page is abandoned the key is never attached, and this is what discards it.
const UnattachedTunnelKeyTTL = 24 * time.Hour

// DiscardUnattachedTunnelKeys removes keys nothing claimed within the TTL.
func (s *McpTunnelStore) DiscardUnattachedTunnelKeys(ctx context.Context) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	if err := s.tunnelKeyQueries.DeleteUnattachedMcpConnectionTunnelKeys(ctx, time.Now().Add(-UnattachedTunnelKeyTTL)); err != nil {
		return err
	}
	return commit()
}
