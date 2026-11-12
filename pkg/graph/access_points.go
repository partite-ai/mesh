package graph

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/optional"
)

func (r *Resolver) accessPointURL(ctx context.Context, id configuration.AccessPointID) string {
	base := r.publicBaseURL
	if base == nil {
		base = baseurl.BaseURL(ctx)
	}
	if base == nil {
		base = &url.URL{Path: "/"}
	}
	return accesspoint.AccessPointURL(base, id.ExternalRepresentation())
}

func validationError(format string, args ...any) error {
	return errors.Enhanced(fmt.Errorf(format, args...)).WithCategory(errors.ErrorCategoryValidation)
}

// clientTokenLifetimeSeconds checks a lifetime from input against the bounds
// a replaced signing key is kept for.
func clientTokenLifetimeSeconds(seconds int) (int, error) {
	lifetime := time.Duration(seconds) * time.Second
	if lifetime < accesspoint.MinClientTokenLifetime || lifetime > accesspoint.MaxClientTokenLifetime {
		return 0, validationError("clientTokenLifetimeSeconds must be from %d to %d",
			int(accesspoint.MinClientTokenLifetime.Seconds()), int(accesspoint.MaxClientTokenLifetime.Seconds()))
	}
	return seconds, nil
}

func checkAbsoluteURL(field, value string) error {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return validationError("%s must be an absolute http or https URL", field)
	}
	// A URL is shown and logged where a secret must not be.
	if parsed.User != nil {
		return validationError("%s can't hold credentials", field)
	}
	return nil
}

// setAccessPointIssuers replaces an access point's trusted issuers with
// issuers.
func (r *Resolver) setAccessPointIssuers(ctx context.Context, id configuration.AccessPointID, issuers []*model.AccessPointIssuerInput) error {
	if err := r.accessPointIssuerQueries.DeleteAccessPointIssuers(ctx, id); err != nil {
		return err
	}
	accessPointURL := r.accessPointURL(ctx, id)
	for _, issuer := range issuers {
		if issuer.Issuer == "" {
			return validationError("an issuer needs its iss")
		}
		// Tokens with the access point's own URL as iss are the ones it issues
		// to its clients, checked with its signing keys.
		if issuer.Issuer == accessPointURL {
			return validationError("an issuer may not use the access point's URL as its iss")
		}

		audience := optional.Of(accessPointURL)
		if issuer.Audience.IsSet() {
			audience = optional.OfPtr(issuer.Audience.Value())
		}

		jwksURL := issuer.JwksURL.Value()
		jwks := issuer.Jwks.Value()
		if (jwksURL == nil) == (jwks == nil) {
			return validationError("an issuer sets exactly one of jwksUrl and jwks")
		}
		var storedJWKS optional.Optional[json.RawMessage]
		if jwksURL != nil {
			if err := checkAbsoluteURL("jwksUrl", *jwksURL); err != nil {
				return err
			}
		} else {
			encoded, err := json.Marshal(jwks)
			if err != nil {
				return err
			}
			set, err := jwk.Parse(encoded)
			if err != nil || set.Len() == 0 {
				return validationError("jwks must be a JSON Web Key Set with at least one key")
			}
			storedJWKS = optional.Of(json.RawMessage(encoded))
		}

		if _, err := r.accessPointIssuerQueries.CreateAccessPointIssuer(ctx, id, issuer.Issuer, audience, optional.OfPtr(jwksURL), storedJWKS); err != nil {
			return err
		}
	}
	return nil
}

// clientClaims checks the claims of a client from input and encodes them for
// storing. A client with no claims stores an empty object.
func clientClaims(input graphql.Omittable[any]) (json.RawMessage, error) {
	claims := input.Value()
	if claims == nil {
		return json.RawMessage("{}"), nil
	}
	object, ok := claims.(map[string]any)
	if !ok {
		return nil, validationError("claims must be a JSON object")
	}
	for name := range object {
		if slices.Contains(accesspoint.ReservedClaims, name) {
			return nil, validationError("claims may not set %s", name)
		}
	}
	return json.Marshal(object)
}

// createAccessPointClient creates a client of an access point, which takes
// the unattached secrets secretIDs and has the redirect URIs redirectURIs.
func (r *Resolver) createAccessPointClient(ctx context.Context, accessPointID configuration.AccessPointID, name string, claimsInput graphql.Omittable[any], secretIDs []configuration.AccessPointClientSecretID, redirectURIs []string) (*configuration.AccessPointClient, error) {
	claims, err := clientClaims(claimsInput)
	if err != nil {
		return nil, err
	}
	client, err := r.accessPointClientQueries.CreateAccessPointClient(ctx, accessPointID, name, claims)
	if err != nil {
		log.Error(ctx, "failed to create access point client", "error", err)
		return nil, err
	}
	if err := r.attachAccessPointClientSecrets(ctx, client.ID, secretIDs); err != nil {
		return nil, err
	}
	if err := r.setAccessPointClientRedirectURIs(ctx, client.ID, redirectURIs); err != nil {
		return nil, err
	}
	return client, nil
}

// setAccessPointClientRedirectURIs replaces a client's redirect URIs with
// redirectURIs.
func (r *Resolver) setAccessPointClientRedirectURIs(ctx context.Context, clientID configuration.AccessPointClientID, redirectURIs []string) error {
	for i, uri := range redirectURIs {
		if err := accesspoint.CheckRedirectURI(uri); err != nil {
			return validationError("redirectUris: %s: %v", uri, err)
		}
		if slices.Contains(redirectURIs[:i], uri) {
			return validationError("redirectUris: %s is given twice", uri)
		}
	}
	if err := r.accessPointClientRedirectUriQueries.DeleteAccessPointClientRedirectUris(ctx, clientID); err != nil {
		log.Error(ctx, "failed to delete access point client redirect URIs", "error", err)
		return err
	}
	for _, uri := range redirectURIs {
		if _, err := r.accessPointClientRedirectUriQueries.CreateAccessPointClientRedirectUri(ctx, clientID, uri); err != nil {
			log.Error(ctx, "failed to create access point client redirect URI", "error", err)
			return err
		}
	}
	return nil
}

// attachAccessPointClientSecrets has a client take unattached secrets. A
// secret that is not there, or that a client took already, is not found.
func (r *Resolver) attachAccessPointClientSecrets(ctx context.Context, clientID configuration.AccessPointClientID, secretIDs []configuration.AccessPointClientSecretID) error {
	for _, secretID := range secretIDs {
		_, err := r.accessPointClientSecretQueries.AttachAccessPointClientSecret(ctx, secretID, clientID)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.Enhanced(fmt.Errorf("no unattached secret %s", secretID.ExternalRepresentation())).
				WithCategory(errors.ErrorCategoryNotFound).WithUserMessage("secret not found")
		}
		if err != nil {
			log.Error(ctx, "failed to attach access point client secret", "error", err)
			return err
		}
	}
	return nil
}

// changeAccessPointClients deletes, changes and creates the clients of an
// access point as an update asks.
func (r *Resolver) changeAccessPointClients(ctx context.Context, accessPointID configuration.AccessPointID, input model.UpdateAccessPoint) error {
	for _, clientID := range input.DeleteClientIDs.Value() {
		if _, err := r.accessPointClientOf(ctx, accessPointID, clientID); err != nil {
			return err
		}
		if err := r.accessPointClientQueries.DeleteAccessPointClient(ctx, clientID); err != nil {
			log.Error(ctx, "failed to delete access point client", "accessPointClientID", clientID, "error", err)
			return err
		}
	}

	for _, edit := range input.UpdateClients.Value() {
		client, err := r.accessPointClientOf(ctx, accessPointID, edit.ID)
		if err != nil {
			return err
		}
		if edit.Name.IsSet() || edit.Claims.IsSet() {
			var claims optional.Optional[json.RawMessage]
			if edit.Claims.IsSet() {
				encoded, err := clientClaims(edit.Claims)
				if err != nil {
					return err
				}
				claims = optional.Of(encoded)
			}
			if _, err := r.accessPointClientQueries.UpdateAccessPointClient(ctx, edit.ID, OptOfOmittable(edit.Name), claims); err != nil {
				log.Error(ctx, "failed to update access point client", "error", err)
				return err
			}
		}
		for _, secretID := range edit.DeleteSecretIDs.Value() {
			secret, err := r.accessPointClientSecretQueries.GetAccessPointClientSecret(ctx, secretID)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && secret.AccessPointClientID != optional.Of(client.ID)) {
				return errors.Enhanced(fmt.Errorf("client %s has no secret %s", client.ID.ExternalRepresentation(), secretID.ExternalRepresentation())).
					WithCategory(errors.ErrorCategoryNotFound).WithUserMessage("secret not found")
			}
			if err != nil {
				return err
			}
			if err := r.accessPointClientSecretQueries.DeleteAccessPointClientSecret(ctx, secretID); err != nil {
				log.Error(ctx, "failed to delete access point client secret", "accessPointClientSecretID", secretID, "error", err)
				return err
			}
		}
		if err := r.attachAccessPointClientSecrets(ctx, client.ID, edit.AddSecretIDs.Value()); err != nil {
			return err
		}
		if edit.RedirectUris.IsSet() {
			if err := r.setAccessPointClientRedirectURIs(ctx, client.ID, edit.RedirectUris.Value()); err != nil {
				return err
			}
		}
	}

	for _, settings := range input.CreateClients.Value() {
		if _, err := r.createAccessPointClient(ctx, accessPointID, settings.Name, settings.Claims, settings.SecretIDs.Value(), settings.RedirectUris.Value()); err != nil {
			return err
		}
	}
	return nil
}

// accessPointClientOf returns a client of an access point. A client of
// another access point is not found.
func (r *Resolver) accessPointClientOf(ctx context.Context, accessPointID configuration.AccessPointID, clientID configuration.AccessPointClientID) (*configuration.AccessPointClient, error) {
	client, err := r.accessPointClientQueries.GetAccessPointClient(ctx, clientID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && client.AccessPointID != accessPointID) {
		return nil, errors.Enhanced(fmt.Errorf("access point %s has no client %s", accessPointID.ExternalRepresentation(), clientID.ExternalRepresentation())).
			WithCategory(errors.ErrorCategoryNotFound).WithUserMessage("client not found")
	}
	return client, err
}
