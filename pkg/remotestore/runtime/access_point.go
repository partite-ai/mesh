package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// AccessPointResolver reads access points from the configuration server.
// Client secrets are checked there, never here.
type AccessPointResolver struct {
	// accessPoints reads access points, keeping them in a cache. clients reads
	// clients, which are never kept.
	accessPoints *remoteStoreClient
	clients      *remoteStoreClient
}

var _ accesspoint.Resolver = (*AccessPointResolver)(nil)

// NewAccessPointResolver returns a resolver that keeps the access points it
// fetched in cache.
func NewAccessPointResolver(serverURL *url.URL, apiToken string, cache *ConfigCache) *AccessPointResolver {
	return &AccessPointResolver{
		accessPoints: &remoteStoreClient{baseURL: serverURL, apiToken: apiToken, cache: cache},
		clients:      &remoteStoreClient{baseURL: serverURL, apiToken: apiToken},
	}
}

func (s *AccessPointResolver) ResolveAccessPoint(ctx context.Context, id string) (accesspoint.Executor, error) {
	accessPoint, err := s.getAccessPoint(ctx, id)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, fn func(ctx context.Context, accessPoint *accesspoint.AccessPoint)) {
		fn(ctx, accessPoint)
	}, nil
}

func (s *AccessPointResolver) getAccessPoint(ctx context.Context, id string) (*accesspoint.AccessPoint, error) {
	var fetched remotestore.AccessPoint
	err := s.accessPoints.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/accesspoints/%s", url.PathEscape(id)),
		Target: &fetched,
	})
	if statusErr := (*statusError)(nil); errors.As(err, &statusErr) && statusErr.code == http.StatusNotFound {
		return nil, accesspoint.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("error fetching access point: %w", err)
	}

	accessPoint := &accesspoint.AccessPoint{
		ID:                     fetched.ID,
		Tags:                   fetched.Tags,
		AuthorizationServerURL: fetched.AuthorizationServerURL,
		IssuesTokens:           fetched.IssuesTokens,
	}
	for _, issuer := range fetched.Issuers {
		accessPoint.Issuers = append(accessPoint.Issuers, accesspoint.Issuer{
			Issuer:   issuer.Issuer,
			Audience: issuer.Audience,
			JwksURL:  issuer.JwksURL,
			JWKS:     issuer.JWKS,
		})
	}
	return accessPoint, nil
}

func (s *AccessPointResolver) ResolveClient(ctx context.Context, accessPointID, clientID, secret string) (accesspoint.ClientExecutor, error) {
	var resolved remotestore.AccessPointClient
	err := s.clients.Post(ctx, requestInfo{
		Path:   fmt.Sprintf("/accesspoints/%s/clients/resolve", url.PathEscape(accessPointID)),
		Target: &resolved,
	}, remotestore.AccessPointClientPresentation{ClientID: clientID, Secret: secret})
	if statusErr := (*statusError)(nil); errors.As(err, &statusErr) && statusErr.code == http.StatusUnauthorized {
		return nil, accesspoint.ErrInvalidClient
	}
	if err != nil {
		return nil, fmt.Errorf("error resolving access point client: %w", err)
	}
	return resolvedClientExecutor(accessPointID, resolved), nil
}

func (s *AccessPointResolver) ResolveClientForAuthorization(ctx context.Context, accessPointID, clientID string) (accesspoint.ClientExecutor, error) {
	var resolved remotestore.AccessPointClient
	err := s.clients.Get(ctx, requestInfo{
		Path:   fmt.Sprintf("/accesspoints/%s/clients/%s", url.PathEscape(accessPointID), url.PathEscape(clientID)),
		Target: &resolved,
	})
	if statusErr := (*statusError)(nil); errors.As(err, &statusErr) && statusErr.code == http.StatusNotFound {
		return nil, accesspoint.ErrInvalidClient
	}
	if err != nil {
		return nil, fmt.Errorf("error fetching access point client: %w", err)
	}
	return resolvedClientExecutor(accessPointID, resolved), nil
}

func resolvedClientExecutor(accessPointID string, resolved remotestore.AccessPointClient) accesspoint.ClientExecutor {
	client := &accesspoint.Client{
		AccessPointID: accessPointID,
		ClientID:      resolved.ClientID,
		Claims:        resolved.Claims,
		TokenLifetime: time.Duration(resolved.TokenLifetimeSeconds) * time.Second,
		RedirectURIs:  resolved.RedirectURIs,
	}
	return func(ctx context.Context, fn func(ctx context.Context, client *accesspoint.Client)) {
		fn(ctx, client)
	}
}
