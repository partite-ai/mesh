package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/pwhash"
)

// AccessPointResolver finds access points and their clients in the
// configuration database.
type AccessPointResolver struct {
	db           *tx.DB
	accessPoints configuration.AccessPointQueries
	issuers      configuration.AccessPointIssuerQueries
	clients      configuration.AccessPointClientQueries
	secrets      configuration.AccessPointClientSecretQueries
	redirectURIs configuration.AccessPointClientRedirectUriQueries
}

var _ accesspoint.Resolver = (*AccessPointResolver)(nil)

func NewAccessPointResolver(db *tx.DB) *AccessPointResolver {
	return &AccessPointResolver{
		db:           db,
		accessPoints: configuration.NewAccessPointQueries(db),
		issuers:      configuration.NewAccessPointIssuerQueries(db),
		clients:      configuration.NewAccessPointClientQueries(db),
		secrets:      configuration.NewAccessPointClientSecretQueries(db),
		redirectURIs: configuration.NewAccessPointClientRedirectUriQueries(db),
	}
}

func (r *AccessPointResolver) ResolveAccessPoint(ctx context.Context, id string) (accesspoint.Executor, error) {
	accessPoint, err := r.GetAccessPoint(ctx, id)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, fn func(ctx context.Context, accessPoint *accesspoint.AccessPoint)) {
		fn(ctx, accessPoint)
	}, nil
}

// GetAccessPoint returns an access point with its issuers, or
// accesspoint.ErrNotFound.
func (r *AccessPointResolver) GetAccessPoint(ctx context.Context, id string) (*accesspoint.AccessPoint, error) {
	accessPointID, err := common.ParseID[configuration.AccessPoint](id)
	if err != nil {
		return nil, accesspoint.ErrNotFound
	}

	ctx, _, done, err := r.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer done()

	stored, err := r.accessPoints.GetAccessPoint(ctx, accessPointID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, accesspoint.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	issuers, err := r.issuers.FindAccessPointIssuers(ctx, accessPointID)
	if err != nil {
		return nil, err
	}
	clients, err := r.clients.FindAccessPointClients(ctx, accessPointID)
	if err != nil {
		return nil, err
	}

	accessPoint := &accesspoint.AccessPoint{
		ID:                     stored.ID.ExternalRepresentation(),
		Tags:                   stored.Tags,
		AuthorizationServerURL: stored.AuthorizationServerURL.Value(),
		IssuesTokens:           len(clients) > 0,
	}
	for _, issuer := range issuers {
		accessPoint.Issuers = append(accessPoint.Issuers, accesspoint.Issuer{
			Issuer:   issuer.Issuer,
			Audience: issuer.Audience.Value(),
			JwksURL:  issuer.JwksURL.Value(),
			JWKS:     issuer.JWKS.Value(),
		})
	}
	return accessPoint, nil
}

func (r *AccessPointResolver) ResolveClient(ctx context.Context, accessPointID, clientID, secret string) (accesspoint.ClientExecutor, error) {
	client, secretID, err := r.MatchClient(ctx, accessPointID, clientID, secret)
	if err != nil {
		return nil, err
	}
	// Recording use is advisory: it tells an operator when an old secret is
	// safe to delete, and failing to record it must not refuse the client.
	if err := r.TouchClientSecret(ctx, secretID); err != nil {
		log.Warn(ctx, "failed to record access point client secret use", "error", err)
	}
	return func(ctx context.Context, fn func(ctx context.Context, client *accesspoint.Client)) {
		fn(ctx, client)
	}, nil
}

// MatchClient returns the client a client ID and secret sign in as, and the
// secret that matched, or accesspoint.ErrInvalidClient. A client signs in
// with any of its secrets that has not expired.
func (r *AccessPointResolver) MatchClient(ctx context.Context, accessPointID, clientID, secret string) (*accesspoint.Client, configuration.AccessPointClientSecretID, error) {
	var none configuration.AccessPointClientSecretID
	id, err := common.ParseID[configuration.AccessPoint](accessPointID)
	if err != nil {
		return nil, none, accesspoint.ErrInvalidClient
	}

	ctx, _, done, err := r.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return nil, none, err
	}
	defer done()

	client, err := r.clients.GetAccessPointClientByClientID(ctx, id, clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, none, accesspoint.ErrInvalidClient
	}
	if err != nil {
		return nil, none, err
	}
	secrets, err := r.secrets.FindAccessPointClientSecrets(ctx, client.ID)
	if err != nil {
		return nil, none, err
	}
	now := time.Now()
	i := slices.IndexFunc(secrets, func(stored *configuration.AccessPointClientSecret) bool {
		if stored.ExpiresAt.HasValue() && !now.Before(stored.ExpiresAt.Value()) {
			return false
		}
		_, err := pwhash.VerifyHash([]byte(secret), stored.SecretHash, pwhash.CredentialTypeAPIKey)
		return err == nil
	})
	if i < 0 {
		return nil, none, accesspoint.ErrInvalidClient
	}

	resolved, err := r.resolvedClient(ctx, client)
	if err != nil {
		return nil, none, err
	}
	return resolved, secrets[i].ID, nil
}

func (r *AccessPointResolver) ResolveClientForAuthorization(ctx context.Context, accessPointID, clientID string) (accesspoint.ClientExecutor, error) {
	client, err := r.FindClient(ctx, accessPointID, clientID)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, fn func(ctx context.Context, client *accesspoint.Client)) {
		fn(ctx, client)
	}, nil
}

// FindClient returns a client of an access point by its client ID, with no
// secret, or accesspoint.ErrInvalidClient. It is only for the authorization
// endpoint; signing in is MatchClient.
func (r *AccessPointResolver) FindClient(ctx context.Context, accessPointID, clientID string) (*accesspoint.Client, error) {
	id, err := common.ParseID[configuration.AccessPoint](accessPointID)
	if err != nil {
		return nil, accesspoint.ErrInvalidClient
	}

	ctx, _, done, err := r.db.TransactionCtx(ctx, &tx.Opts{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer done()

	client, err := r.clients.GetAccessPointClientByClientID(ctx, id, clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, accesspoint.ErrInvalidClient
	}
	if err != nil {
		return nil, err
	}
	return r.resolvedClient(ctx, client)
}

// resolvedClient is a stored client as the access point uses it, with its
// access point's token lifetime and its redirect URIs.
func (r *AccessPointResolver) resolvedClient(ctx context.Context, client *configuration.AccessPointClient) (*accesspoint.Client, error) {
	accessPoint, err := r.accessPoints.GetAccessPoint(ctx, client.AccessPointID)
	if err != nil {
		return nil, err
	}
	var claims map[string]any
	if err := json.Unmarshal(client.Claims, &claims); err != nil {
		return nil, fmt.Errorf("reading client claims: %w", err)
	}
	stored, err := r.redirectURIs.FindAccessPointClientRedirectUris(ctx, client.ID)
	if err != nil {
		return nil, err
	}
	redirectURIs := make([]string, 0, len(stored))
	for _, redirectURI := range stored {
		redirectURIs = append(redirectURIs, redirectURI.URI)
	}
	return &accesspoint.Client{
		AccessPointID: client.AccessPointID.ExternalRepresentation(),
		ClientID:      client.ClientID,
		Claims:        claims,
		TokenLifetime: time.Duration(accessPoint.ClientTokenLifetimeSeconds) * time.Second,
		RedirectURIs:  redirectURIs,
	}, nil
}

// TouchClientSecret records that a client secret was used.
func (r *AccessPointResolver) TouchClientSecret(ctx context.Context, id configuration.AccessPointClientSecretID) error {
	ctx, commit, done, err := r.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	if err := r.secrets.TouchAccessPointClientSecret(ctx, id, time.Now()); err != nil {
		return err
	}
	return commit()
}

// UnattachedClientSecretTTL is how long a client secret nothing has claimed is
// kept.
//
// A secret is made when it is asked for, so it can be shown then. If the form
// is abandoned the secret is never attached, and this is what discards it.
const UnattachedClientSecretTTL = 24 * time.Hour

// DiscardUnattachedClientSecrets removes client secrets nothing claimed within
// the TTL.
func (r *AccessPointResolver) DiscardUnattachedClientSecrets(ctx context.Context) error {
	ctx, commit, done, err := r.db.TransactionCtx(ctx, nil)
	if err != nil {
		return err
	}
	defer done()

	if err := r.secrets.DeleteUnattachedAccessPointClientSecrets(ctx, time.Now().Add(-UnattachedClientSecretTTL)); err != nil {
		return err
	}
	return commit()
}
