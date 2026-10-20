package configuration_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/optional"
)

type accessPointFixture struct {
	txDB          *tx.DB
	resolver      *confruntime.AccessPointResolver
	accessPointID configuration.AccessPointID
	client        *configuration.AccessPointClient
	secret        string
}

// newAccessPointFixture makes an access point with one trusted issuer and one
// client holding one secret.
func newAccessPointFixture(t *testing.T) *accessPointFixture {
	t.Helper()
	ctx := context.Background()
	f := &accessPointFixture{txDB: setup(t)}
	f.resolver = confruntime.NewAccessPointResolver(f.txDB)

	_, err := tx.DoTx(ctx, f.txDB, nil, func(ctx context.Context) (struct{}, error) {
		accessPoint, err := configuration.NewAccessPointQueries(f.txDB).CreateAccessPoint(ctx, &configuration.AccessPointCreateParams{
			Name:                       "partners",
			Tags:                       []*common.Tag{{Name: "tier", Value: "gold"}},
			ClientTokenLifetimeSeconds: 3600,
		})
		if err != nil {
			return struct{}{}, err
		}
		f.accessPointID = accessPoint.ID
		if _, err := configuration.NewAccessPointIssuerQueries(f.txDB).CreateAccessPointIssuer(ctx, accessPoint.ID, "https://idp.example",
			optional.Of("https://mesh.example/access-points/x"), optional.Of("https://idp.example/jwks"), optional.Uninitialized[json.RawMessage]()); err != nil {
			return struct{}{}, err
		}
		f.client, err = configuration.NewAccessPointClientQueries(f.txDB).CreateAccessPointClient(ctx, accessPoint.ID, "backend", json.RawMessage(`{"team":"ops"}`))
		if err != nil {
			return struct{}{}, err
		}
		_, f.secret, err = configuration.NewAccessPointClientSecretQueries(f.txDB).CreateAccessPointClientSecret(ctx, optional.Of(f.client.ID), optional.Uninitialized[time.Time]())
		return struct{}{}, err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return f
}

func TestGetAccessPoint(t *testing.T) {
	f := newAccessPointFixture(t)
	ctx := context.Background()

	got, err := f.resolver.GetAccessPoint(ctx, f.accessPointID.ExternalRepresentation())
	if err != nil {
		t.Fatal(err)
	}
	if !got.IssuesTokens || len(got.Tags) != 1 ||
		len(got.Issuers) != 1 || got.Issuers[0].JwksURL != "https://idp.example/jwks" {
		t.Errorf("access point = %+v", got)
	}

	if _, err := f.resolver.GetAccessPoint(ctx, "capt_nonsense"); !errors.Is(err, accesspoint.ErrNotFound) {
		t.Errorf("unknown access point: err = %v", err)
	}
}

// A client signs in with any of its secrets that has not expired, which is what
// lets a secret be replaced without changing the client ID.
func TestResolveClient(t *testing.T) {
	f := newAccessPointFixture(t)
	ctx := context.Background()
	accessPointID := f.accessPointID.ExternalRepresentation()

	client, _, err := f.resolver.MatchClient(ctx, accessPointID, f.client.ClientID, f.secret)
	if err != nil {
		t.Fatalf("MatchClient: %v", err)
	}
	if client.AccessPointID != accessPointID || client.ClientID != f.client.ClientID || client.Claims["team"] != "ops" || client.TokenLifetime != time.Hour {
		t.Errorf("client = %+v", client)
	}
	if _, err := f.resolver.ResolveClient(ctx, accessPointID, f.client.ClientID, f.secret); err != nil {
		t.Fatalf("ResolveClient: %v", err)
	}

	second, err := tx.DoTx(ctx, f.txDB, nil, func(ctx context.Context) (string, error) {
		_, secret, err := configuration.NewAccessPointClientSecretQueries(f.txDB).CreateAccessPointClientSecret(ctx, optional.Of(f.client.ID), optional.Uninitialized[time.Time]())
		return secret, err
	})
	if err != nil {
		t.Fatal(err)
	}
	expired, err := tx.DoTx(ctx, f.txDB, nil, func(ctx context.Context) (string, error) {
		_, secret, err := configuration.NewAccessPointClientSecretQueries(f.txDB).CreateAccessPointClientSecret(ctx, optional.Of(f.client.ID), optional.Of(time.Now().Add(-time.Minute)))
		return secret, err
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, clientID, secret string
		ok                     bool
	}{
		{"second secret", f.client.ClientID, second, true},
		{"expired secret", f.client.ClientID, expired, false},
		{"wrong secret", f.client.ClientID, f.secret + "x", false},
		{"unknown client", "C2", f.secret, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.resolver.ResolveClient(ctx, accessPointID, tc.clientID, tc.secret)
			if tc.ok && err != nil {
				t.Errorf("err = %v", err)
			}
			if !tc.ok && !errors.Is(err, accesspoint.ErrInvalidClient) {
				t.Errorf("err = %v, want ErrInvalidClient", err)
			}
		})
	}

	secrets, err := tx.DoTx(ctx, f.txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*configuration.AccessPointClientSecret, error) {
		return configuration.NewAccessPointClientSecretQueries(f.txDB).FindAccessPointClientSecrets(ctx, f.client.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !secrets[0].LastUsedAt.HasValue() || !secrets[1].LastUsedAt.HasValue() || secrets[2].LastUsedAt.HasValue() {
		t.Errorf("last used = %v %v %v, want the two used secrets set", secrets[0].LastUsedAt, secrets[1].LastUsedAt, secrets[2].LastUsedAt)
	}
}

// Deleting an access point deletes its issuers, clients and secrets.
func TestDeletingAnAccessPointDeletesWhatBelongsToIt(t *testing.T) {
	f := newAccessPointFixture(t)
	ctx := context.Background()

	if _, err := tx.DoTx(ctx, f.txDB, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, configuration.NewAccessPointQueries(f.txDB).DeleteAccessPoint(ctx, f.accessPointID)
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := f.resolver.ResolveClient(ctx, f.accessPointID.ExternalRepresentation(), f.client.ClientID, f.secret); !errors.Is(err, accesspoint.ErrInvalidClient) {
		t.Errorf("client after delete: err = %v", err)
	}
	secrets, err := tx.DoTx(ctx, f.txDB, &tx.Opts{ReadOnly: true}, func(ctx context.Context) ([]*configuration.AccessPointClientSecret, error) {
		return configuration.NewAccessPointClientSecretQueries(f.txDB).FindAccessPointClientSecrets(ctx, f.client.ID)
	})
	if err != nil || len(secrets) != 0 {
		t.Errorf("secrets after delete = %v, err = %v", secrets, err)
	}
}

// A client is found by its client ID alone for the authorization endpoint,
// with its redirect URIs. An unknown client is invalid.
func TestFindClient(t *testing.T) {
	f := newAccessPointFixture(t)
	ctx := context.Background()
	accessPointID := f.accessPointID.ExternalRepresentation()

	_, err := tx.DoTx(ctx, f.txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, err := configuration.NewAccessPointClientRedirectUriQueries(f.txDB).CreateAccessPointClientRedirectUri(ctx, f.client.ID, "https://app.example/callback")
		return struct{}{}, err
	})
	if err != nil {
		t.Fatal(err)
	}

	client, err := f.resolver.FindClient(ctx, accessPointID, f.client.ClientID)
	if err != nil {
		t.Fatalf("FindClient: %v", err)
	}
	if client.ClientID != f.client.ClientID || client.Claims["team"] != "ops" || client.TokenLifetime != time.Hour ||
		len(client.RedirectURIs) != 1 || client.RedirectURIs[0] != "https://app.example/callback" {
		t.Errorf("client = %+v", client)
	}
	for _, tc := range []struct{ accessPointID, clientID string }{
		{accessPointID, "UNKNOWN"},
		{"capt_999999", f.client.ClientID},
		{"not-an-id", f.client.ClientID},
	} {
		if _, err := f.resolver.FindClient(ctx, tc.accessPointID, tc.clientID); !errors.Is(err, accesspoint.ErrInvalidClient) {
			t.Errorf("FindClient(%s, %s) = %v, want ErrInvalidClient", tc.accessPointID, tc.clientID, err)
		}
	}
}
