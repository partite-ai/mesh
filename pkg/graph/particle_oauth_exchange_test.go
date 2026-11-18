package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/client"
	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/oauth"
	"github.com/partite-ai/mesh/pkg/particle"
)

// An install that fails before it is written leaves the OAuth exchange of
// its credential in place, so a retry with the same exchange works; the
// install that is written consumes it when it stores the credential.
func TestAParticleInstallConsumesItsExchangeOnlyWhenItStoresTheCredential(t *testing.T) {
	ctx := context.Background()
	r, txDB := configTestResolver(t)
	exchanges := oauth.NewMemExchangeStore()
	defer exchanges.Close()
	r.oauthExchangeStore = exchanges

	artifact, err := inTx(t, txDB, func(ctx context.Context) (*configuration.ParticleArtifact, error) {
		code, err := r.blobs.PutBytes(ctx, []byte("code"))
		if err != nil {
			return nil, err
		}
		return r.particleArtifactQueries.CreateParticleArtifact(ctx, &configuration.ParticleArtifactCreateParams{
			Name:    "p",
			Version: "1",
			ManifestJSON: []byte(`{"name":"p","version":"1","tools":[],"credentials":{"github":{"methods":{"oauth":{
				"type":"oauth2","flows":["authorization-code"],"authorizationUrl":"https://auth.example/authorize","tokenUrl":"https://auth.example/token"}}}}}`),
			BlobID:         code,
			ArtifactSHA256: "sha",
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	exchangeID, err := exchanges.Store(ctx, &oauth.Exchange{ClientID: "client", TokenURL: "https://auth.example/token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := exchanges.Complete(ctx, exchangeID, &oauth2.Token{AccessToken: "authorized", TokenType: "Bearer"}); err != nil {
		t.Fatal(err)
	}
	authorized := map[string]any{"credentialName": "github", "method": "oauth", "oauth2ExchangeId": exchangeID}

	install := func(credentials ...map[string]any) (string, error) {
		var out struct{ CreateInstalledParticle struct{ ID string } }
		err := graphQLClient(r).Post(`mutation($input: CreateInstalledParticleInput!) { createInstalledParticle(input: $input) { id } }`,
			&out, client.Var("input", map[string]any{
				"name": "p", "artifactID": artifact.ID.ExternalRepresentation(), "credentials": credentials, "mounts": []any{},
			}))
		return out.CreateInstalledParticle.ID, err
	}

	undeclared := map[string]any{"credentialName": "undeclared", "method": "value", "raw": map[string]any{"value": "x"}}
	if _, err := install(authorized, undeclared); err == nil || !strings.Contains(err.Error(), "undeclared") {
		t.Fatalf("an install with an undeclared credential: %v; want it refused for that credential", err)
	}
	if _, _, err := exchanges.Peek(ctx, exchangeID); err != nil {
		t.Fatalf("the failed install consumed the exchange: %v", err)
	}

	id, err := install(authorized)
	if err != nil {
		t.Fatalf("retrying with the same exchange: %v", err)
	}
	stored, err := particle.NewCredentialStore(r.credentials, particle.ID(id)).GetByName(ctx, "github")
	if err != nil || stored.Method != "oauth" {
		t.Errorf("stored credential = %+v, %v; want the oauth one", stored, err)
	}
	if _, _, err := exchanges.Peek(ctx, exchangeID); err == nil {
		t.Error("the exchange is still there after the install stored its token")
	}
}
