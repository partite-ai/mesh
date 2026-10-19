package graph

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	confruntime "github.com/partite-ai/mesh/pkg/datastore/configuration/runtime"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

func accessPointTestResolver(t *testing.T) *Resolver {
	t.Helper()
	r, _ := configTestResolver(t)
	r.publicBaseURL, _ = url.Parse("https://mesh.example")
	return r
}

func strPtr(s string) *string { return &s }

// An issuer whose audience is left out takes the access point's URL; one set
// to null checks no audience.
func TestCreateAccessPointDefaultsIssuerAudience(t *testing.T) {
	r := accessPointTestResolver(t)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{
			Name: "partners",
			Issuers: graphql.OmittableOf([]*model.AccessPointIssuerInput{
				{Issuer: "https://idp.example", JwksURL: graphql.OmittableOf(strPtr("https://idp.example/jwks"))},
				{Issuer: "https://other.example", Audience: graphql.OmittableOf[*string](nil), JwksURL: graphql.OmittableOf(strPtr("https://other.example/jwks"))},
			}),
		})
	})
	if err != nil {
		t.Fatalf("CreateAccessPoint: %v", err)
	}
	if created.ClientTokenLifetimeSeconds != 3600 {
		t.Errorf("lifetime = %d, want 3600", created.ClientTokenLifetimeSeconds)
	}
	issuers, err := inTx(t, r.db, func(ctx context.Context) ([]*configuration.AccessPointIssuer, error) {
		return r.AccessPoint().Issuers(ctx, created)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "https://mesh.example/access-points/" + created.ID.ExternalRepresentation()
	if len(issuers) != 2 || issuers[0].Audience.Value() != want || issuers[1].Audience.HasValue() {
		t.Errorf("audiences = %v, %v; want %s and none", issuers[0].Audience, issuers[1].Audience, want)
	}
}

func TestCreateAccessPointRefusesBadInput(t *testing.T) {
	r := accessPointTestResolver(t)
	tooShort, tooLong := 60, 100000
	for _, tc := range []struct {
		name  string
		input model.NewAccessPoint
		want  string
	}{
		{"lifetime too short", model.NewAccessPoint{Name: "a", ClientTokenLifetimeSeconds: graphql.OmittableOf(&tooShort)}, "clientTokenLifetimeSeconds"},
		{"lifetime too long", model.NewAccessPoint{Name: "b", ClientTokenLifetimeSeconds: graphql.OmittableOf(&tooLong)}, "clientTokenLifetimeSeconds"},
		{"relative authorization server", model.NewAccessPoint{Name: "c", AuthorizationServerURL: graphql.OmittableOf(strPtr("/login"))}, "authorizationServerUrl"},
		{"issuer with no key set", model.NewAccessPoint{Name: "d", Issuers: graphql.OmittableOf([]*model.AccessPointIssuerInput{{Issuer: "https://idp.example"}})}, "exactly one of jwksUrl and jwks"},
		{"issuer with a bad key set", model.NewAccessPoint{Name: "e", Issuers: graphql.OmittableOf([]*model.AccessPointIssuerInput{{Issuer: "https://idp.example", Jwks: graphql.OmittableOf[any](map[string]any{"keys": []any{}})}})}, "JSON Web Key Set"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
				return r.Mutation().CreateAccessPoint(ctx, tc.input)
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one naming %q", err, tc.want)
			}
		})
	}
}

// The access point's own URL is the iss of the tokens it issues, so no trusted
// issuer may claim it.
func TestAnIssuerMayNotUseTheAccessPointURL(t *testing.T) {
	r := accessPointTestResolver(t)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{Name: "partners"})
	})
	if err != nil {
		t.Fatal(err)
	}
	own := "https://mesh.example/access-points/" + created.ID.ExternalRepresentation()
	_, err = inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().UpdateAccessPoint(ctx, created.ID, model.UpdateAccessPoint{
			Issuers: graphql.OmittableOf([]*model.AccessPointIssuerInput{{Issuer: own, JwksURL: graphql.OmittableOf(strPtr("https://idp.example/jwks"))}}),
		})
	})
	if err == nil || !strings.Contains(err.Error(), "access point's URL") {
		t.Errorf("err = %v", err)
	}
}

// A new client's secret signs in, and a client's claims may not set what mesh
// sets on its tokens.
func TestCreateAccessPointClient(t *testing.T) {
	r := accessPointTestResolver(t)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{Name: "partners"})
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = inTx(t, r.db, func(ctx context.Context) (*model.CreateAccessPointClientResult, error) {
		return r.Mutation().CreateAccessPointClient(ctx, model.NewAccessPointClient{
			AccessPointID: created.ID, Name: "backend", Claims: graphql.OmittableOf[any](map[string]any{"sub": "someone"}),
		})
	})
	if err == nil || !strings.Contains(err.Error(), "may not set sub") {
		t.Errorf("reserved claim: err = %v", err)
	}

	result, err := inTx(t, r.db, func(ctx context.Context) (*model.CreateAccessPointClientResult, error) {
		return r.Mutation().CreateAccessPointClient(ctx, model.NewAccessPointClient{
			AccessPointID: created.ID, Name: "backend", Claims: graphql.OmittableOf[any](map[string]any{"team": "ops"}),
		})
	})
	if err != nil {
		t.Fatalf("CreateAccessPointClient: %v", err)
	}
	if !strings.HasPrefix(result.Secret, "prt_cs_") {
		t.Errorf("secret = %q", result.Secret)
	}
	client, _, err := confruntime.NewAccessPointResolver(r.db).MatchClient(context.Background(), created.ID.ExternalRepresentation(), result.Client.ClientID, result.Secret)
	if err != nil || client.Claims["team"] != "ops" {
		t.Errorf("client = %+v, err = %v", client, err)
	}
}

// An access point is created with its signing keys, and deleting it deletes
// them too.
func TestDeleteAccessPointDeletesItsSigningKeys(t *testing.T) {
	r := accessPointTestResolver(t)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{Name: "partners"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.credentials.Describe(context.Background(), accesspoint.SigningKeysKey(created.ID.ExternalRepresentation())); err != nil {
		t.Fatalf("signing keys after create: %v", err)
	}
	if _, err := inTx(t, r.db, func(ctx context.Context) (*model.DeleteResults, error) {
		return r.Mutation().DeleteAccessPoints(ctx, []configuration.AccessPointID{created.ID})
	}); err != nil {
		t.Fatal(err)
	}
	_, err = r.credentials.Describe(context.Background(), accesspoint.SigningKeysKey(created.ID.ExternalRepresentation()))
	if !errors.Is(err, credential.ErrNotFound) {
		t.Errorf("signing keys after delete: err = %v", err)
	}
	if got, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Query().AccessPoint(ctx, created.ID)
	}); got != nil || err != nil {
		t.Errorf("access point after delete = %v, err = %v", got, err)
	}
}
