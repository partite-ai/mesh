package graph

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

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
		{"authorization server with credentials", model.NewAccessPoint{Name: "f", AuthorizationServerURL: graphql.OmittableOf(strPtr("https://user:secret@idp.example"))}, "authorizationServerUrl can't hold credentials"},
		{"key set URL with credentials", model.NewAccessPoint{Name: "g", Issuers: graphql.OmittableOf([]*model.AccessPointIssuerInput{{Issuer: "https://idp.example", JwksURL: graphql.OmittableOf(strPtr("https://user:secret@idp.example/jwks"))}})}, "jwksUrl can't hold credentials"},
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

// A new client has no secret until one is made for it, that secret signs in,
// and a client's claims may not set what mesh sets on its tokens.
func TestCreateAccessPointClient(t *testing.T) {
	r := accessPointTestResolver(t)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{Name: "partners"})
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPointClient, error) {
		return r.Mutation().CreateAccessPointClient(ctx, model.NewAccessPointClient{
			AccessPointID: created.ID, Name: "backend", Claims: graphql.OmittableOf[any](map[string]any{"sub": "someone"}),
		})
	})
	if err == nil || !strings.Contains(err.Error(), "may not set sub") {
		t.Errorf("reserved claim: err = %v", err)
	}

	client, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPointClient, error) {
		return r.Mutation().CreateAccessPointClient(ctx, model.NewAccessPointClient{
			AccessPointID: created.ID, Name: "backend", Claims: graphql.OmittableOf[any](map[string]any{"team": "ops"}),
		})
	})
	if err != nil {
		t.Fatalf("CreateAccessPointClient: %v", err)
	}
	found, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPointClient, error) {
		return r.Query().AccessPointClient(ctx, client.ID)
	})
	if err != nil || found == nil || found.AccessPointID != created.ID {
		t.Fatalf("looked up client = %+v, %v", found, err)
	}
	secrets, err := inTx(t, r.db, func(ctx context.Context) ([]*configuration.AccessPointClientSecret, error) {
		return r.AccessPointClient().Secrets(ctx, client)
	})
	if err != nil || len(secrets) != 0 {
		t.Errorf("secrets of a new client = %v, %v; want none", secrets, err)
	}

	result, err := inTx(t, r.db, func(ctx context.Context) (*model.CreateAccessPointClientSecretResult, error) {
		return r.Mutation().CreateAccessPointClientSecret(ctx, &client.ID, nil)
	})
	if err != nil {
		t.Fatalf("CreateAccessPointClientSecret: %v", err)
	}
	if !strings.HasPrefix(result.Secret, "prt_cs_") {
		t.Errorf("secret = %q", result.Secret)
	}
	foundSecret, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPointClientSecret, error) {
		return r.Query().AccessPointClientSecret(ctx, result.ClientSecret.ID)
	})
	if err != nil || foundSecret == nil || foundSecret.AccessPointClientID.Value() != client.ID {
		t.Errorf("looked up secret = %+v, %v", foundSecret, err)
	}
	matched, _, err := confruntime.NewAccessPointResolver(r.db).MatchClient(context.Background(), created.ID.ExternalRepresentation(), client.ClientID, result.Secret)
	if err != nil || matched.Claims["team"] != "ops" {
		t.Errorf("client = %+v, err = %v", matched, err)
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

// newSecret makes an unattached client secret.
func newSecret(t *testing.T, r *Resolver) *model.CreateAccessPointClientSecretResult {
	t.Helper()
	created, err := inTx(t, r.db, func(ctx context.Context) (*model.CreateAccessPointClientSecretResult, error) {
		return r.Mutation().CreateAccessPointClientSecret(ctx, nil, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

// clientsOf are the clients of an access point, by name.
func clientsOf(t *testing.T, r *Resolver, accessPoint *configuration.AccessPoint) map[string]*configuration.AccessPointClient {
	t.Helper()
	clients, err := inTx(t, r.db, func(ctx context.Context) ([]*configuration.AccessPointClient, error) {
		return r.AccessPoint().Clients(ctx, accessPoint)
	})
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]*configuration.AccessPointClient, len(clients))
	for _, c := range clients {
		byName[c.Name] = c
	}
	return byName
}

// signsIn reports whether a client's secret gets it a token.
func signsIn(r *Resolver, accessPoint *configuration.AccessPoint, client *configuration.AccessPointClient, secret string) bool {
	_, _, err := confruntime.NewAccessPointResolver(r.db).MatchClient(context.Background(), accessPoint.ID.ExternalRepresentation(), client.ClientID, secret)
	return err == nil
}

// A secret made with no client signs nothing in until a client created with
// the access point takes it.
func TestCreateAccessPointWithClients(t *testing.T) {
	r := accessPointTestResolver(t)
	secret := newSecret(t, r)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{
			Name: "partners",
			Clients: graphql.OmittableOf([]*model.NewAccessPointClientSettings{
				{
					Name:      "backend",
					Claims:    graphql.OmittableOf[any](map[string]any{"team": "ops"}),
					SecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{secret.ClientSecret.ID}),
				},
				{Name: "reports"},
			}),
		})
	})
	if err != nil {
		t.Fatalf("CreateAccessPoint: %v", err)
	}
	clients := clientsOf(t, r, created)
	if len(clients) != 2 || clients["backend"] == nil || clients["reports"] == nil {
		t.Fatalf("clients = %v, want backend and reports", clients)
	}
	client, _, err := confruntime.NewAccessPointResolver(r.db).MatchClient(context.Background(), created.ID.ExternalRepresentation(), clients["backend"].ClientID, secret.Secret)
	if err != nil || client.Claims["team"] != "ops" {
		t.Errorf("backend's secret: client = %+v, err = %v", client, err)
	}
	if signsIn(r, created, clients["reports"], secret.Secret) {
		t.Error("backend's secret signs reports in")
	}
}

// An update deletes, changes and creates an access point's clients, and moves
// secrets on and off them.
func TestUpdateAccessPointChangesItsClients(t *testing.T) {
	r := accessPointTestResolver(t)
	oldSecret, keptSecret := newSecret(t, r), newSecret(t, r)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{
			Name: "partners",
			Clients: graphql.OmittableOf([]*model.NewAccessPointClientSettings{
				{Name: "old", SecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{oldSecret.ClientSecret.ID})},
				{Name: "kept", SecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{keptSecret.ClientSecret.ID})},
			}),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	before := clientsOf(t, r, created)

	replacement, newClientSecret := newSecret(t, r), newSecret(t, r)
	_, err = inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().UpdateAccessPoint(ctx, created.ID, model.UpdateAccessPoint{
			DeleteClientIDs: graphql.OmittableOf([]configuration.AccessPointClientID{before["old"].ID}),
			UpdateClients: graphql.OmittableOf([]*model.AccessPointClientEdit{{
				ID:              before["kept"].ID,
				Name:            graphql.OmittableOf(strPtr("renamed")),
				DeleteSecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{keptSecret.ClientSecret.ID}),
				AddSecretIDs:    graphql.OmittableOf([]configuration.AccessPointClientSecretID{replacement.ClientSecret.ID}),
			}}),
			CreateClients: graphql.OmittableOf([]*model.NewAccessPointClientSettings{
				{Name: "new", SecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{newClientSecret.ClientSecret.ID})},
			}),
		})
	})
	if err != nil {
		t.Fatalf("UpdateAccessPoint: %v", err)
	}

	after := clientsOf(t, r, created)
	if len(after) != 2 || after["renamed"] == nil || after["new"] == nil {
		t.Fatalf("clients = %v, want renamed and new", after)
	}
	if signsIn(r, created, after["renamed"], keptSecret.Secret) {
		t.Error("the deleted secret still signs in")
	}
	if !signsIn(r, created, after["renamed"], replacement.Secret) {
		t.Error("the added secret doesn't sign in")
	}
	if !signsIn(r, created, after["new"], newClientSecret.Secret) {
		t.Error("the new client's secret doesn't sign in")
	}
}

// An update can't change another access point's clients, delete another
// client's secret, or take a secret a client took already.
func TestUpdateAccessPointRefusesAnotherAccessPointsClients(t *testing.T) {
	r := accessPointTestResolver(t)
	create := func(name string) (*configuration.AccessPoint, *configuration.AccessPointClient, *model.CreateAccessPointClientSecretResult) {
		t.Helper()
		secret := newSecret(t, r)
		created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
			return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{
				Name: name,
				Clients: graphql.OmittableOf([]*model.NewAccessPointClientSettings{
					{Name: "client", SecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{secret.ClientSecret.ID})},
				}),
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		return created, clientsOf(t, r, created)["client"], secret
	}
	mine, myClient, _ := create("mine")
	theirs, theirClient, theirSecret := create("theirs")

	for name, input := range map[string]model.UpdateAccessPoint{
		"delete their client": {DeleteClientIDs: graphql.OmittableOf([]configuration.AccessPointClientID{theirClient.ID})},
		"change their client": {UpdateClients: graphql.OmittableOf([]*model.AccessPointClientEdit{{ID: theirClient.ID, Name: graphql.OmittableOf(strPtr("taken"))}})},
		"delete their secret": {UpdateClients: graphql.OmittableOf([]*model.AccessPointClientEdit{{
			ID:              myClient.ID,
			DeleteSecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{theirSecret.ClientSecret.ID}),
		}})},
		"take their secret": {UpdateClients: graphql.OmittableOf([]*model.AccessPointClientEdit{{
			ID:           myClient.ID,
			AddSecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{theirSecret.ClientSecret.ID}),
		}})},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
				return r.Mutation().UpdateAccessPoint(ctx, mine.ID, input)
			})
			if err == nil || !strings.Contains(err.Error(), "no ") {
				t.Errorf("err = %v, want not found", err)
			}
		})
	}
	if !signsIn(r, theirs, theirClient, theirSecret.Secret) {
		t.Error("their client stopped signing in")
	}
	if signsIn(r, mine, myClient, theirSecret.Secret) {
		t.Error("their secret signs my client in")
	}
}

// A secret nothing claimed is discarded after a day; one a client took is
// kept.
func TestUnattachedClientSecretsAreDiscarded(t *testing.T) {
	r := accessPointTestResolver(t)
	kept := newSecret(t, r)
	created, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{
			Name: "partners",
			Clients: graphql.OmittableOf([]*model.NewAccessPointClientSettings{
				{Name: "client", SecretIDs: graphql.OmittableOf([]configuration.AccessPointClientSecretID{kept.ClientSecret.ID})},
			}),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	abandoned := newSecret(t, r)
	if _, err := inTx(t, r.db, func(ctx context.Context) (struct{}, error) {
		_, err := r.db.Exec(ctx, "UPDATE access_point_client_secret SET created_at = ?", time.Now().Add(-48*time.Hour))
		return struct{}{}, err
	}); err != nil {
		t.Fatal(err)
	}

	if err := confruntime.NewAccessPointResolver(r.db).DiscardUnattachedClientSecrets(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPointClientSecret, error) {
		return r.accessPointClientSecretQueries.GetAccessPointClientSecret(ctx, abandoned.ClientSecret.ID)
	}); err == nil {
		t.Error("the abandoned secret was kept")
	}
	if !signsIn(r, created, clientsOf(t, r, created)["client"], kept.Secret) {
		t.Error("the claimed secret was discarded")
	}
}

// A client's redirect URIs are set when it is made, replaced by an update,
// cleared by null and kept when left out. Each is checked.
func TestAccessPointClientRedirectURIs(t *testing.T) {
	r := accessPointTestResolver(t)
	accessPoint, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().CreateAccessPoint(ctx, model.NewAccessPoint{Name: "partners"})
	})
	if err != nil {
		t.Fatal(err)
	}
	redirectURIs := func(client *configuration.AccessPointClient) []string {
		t.Helper()
		uris, err := inTx(t, r.db, func(ctx context.Context) ([]string, error) {
			return r.AccessPointClient().RedirectUris(ctx, client)
		})
		if err != nil {
			t.Fatal(err)
		}
		return uris
	}

	for _, tc := range []struct {
		uris []string
		want string
	}{
		{[]string{"http://app.example/callback"}, "must be https"},
		{[]string{"https://app.example/callback#x"}, "fragment"},
		{[]string{"https://app.example/callback", "https://app.example/callback"}, "given twice"},
	} {
		_, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPointClient, error) {
			return r.Mutation().CreateAccessPointClient(ctx, model.NewAccessPointClient{
				AccessPointID: accessPoint.ID, Name: "inspector", RedirectUris: graphql.OmittableOf(tc.uris),
			})
		})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("redirect URIs %v: err = %v, want %q", tc.uris, err, tc.want)
		}
	}

	client, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPointClient, error) {
		return r.Mutation().CreateAccessPointClient(ctx, model.NewAccessPointClient{
			AccessPointID: accessPoint.ID, Name: "inspector",
			RedirectUris: graphql.OmittableOf([]string{"http://localhost/oauth/callback", "https://app.example/callback"}),
		})
	})
	if err != nil {
		t.Fatalf("CreateAccessPointClient: %v", err)
	}
	if got := strings.Join(redirectURIs(client), " "); got != "http://localhost/oauth/callback https://app.example/callback" {
		t.Errorf("created redirect URIs = %s", got)
	}

	update := func(input model.UpdateAccessPointClient) {
		t.Helper()
		if _, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPointClient, error) {
			return r.Mutation().UpdateAccessPointClient(ctx, client.ID, input)
		}); err != nil {
			t.Fatalf("UpdateAccessPointClient: %v", err)
		}
	}
	update(model.UpdateAccessPointClient{RedirectUris: graphql.OmittableOf([]string{"https://claude.ai/api/mcp/auth_callback"})})
	if got := strings.Join(redirectURIs(client), " "); got != "https://claude.ai/api/mcp/auth_callback" {
		t.Errorf("replaced redirect URIs = %s", got)
	}
	update(model.UpdateAccessPointClient{Name: graphql.OmittableOf(strPtr("renamed"))})
	if got := strings.Join(redirectURIs(client), " "); got != "https://claude.ai/api/mcp/auth_callback" {
		t.Errorf("redirect URIs after an update that leaves them out = %s", got)
	}

	found, err := confruntime.NewAccessPointResolver(r.db).FindClient(context.Background(), accessPoint.ID.ExternalRepresentation(), client.ClientID)
	if err != nil || strings.Join(found.RedirectURIs, " ") != "https://claude.ai/api/mcp/auth_callback" {
		t.Errorf("FindClient = %+v, %v", found, err)
	}

	update(model.UpdateAccessPointClient{RedirectUris: graphql.OmittableOf[[]string](nil)})
	if got := redirectURIs(client); len(got) != 0 {
		t.Errorf("redirect URIs after null = %v", got)
	}

	// The same through updateAccessPoint's client edits.
	if _, err := inTx(t, r.db, func(ctx context.Context) (*configuration.AccessPoint, error) {
		return r.Mutation().UpdateAccessPoint(ctx, accessPoint.ID, model.UpdateAccessPoint{
			UpdateClients: graphql.OmittableOf([]*model.AccessPointClientEdit{{
				ID: client.ID, RedirectUris: graphql.OmittableOf([]string{"https://app.example/callback"}),
			}}),
		})
	}); err != nil {
		t.Fatalf("UpdateAccessPoint: %v", err)
	}
	if got := strings.Join(redirectURIs(client), " "); got != "https://app.example/callback" {
		t.Errorf("redirect URIs after an access point edit = %s", got)
	}
}
