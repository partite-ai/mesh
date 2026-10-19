package graph

import (
	"context"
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
