package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/accesspoint"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

// accessPointTTL bounds how stale a cached access point may be, so a change to
// its targets or issuers reaches this node within a few seconds while a busy
// access point costs one round trip per few seconds rather than per request.
const accessPointTTL = 5 * time.Second

// AccessPointResolver reads access points from the configuration server.
// Client secrets are checked there, never here.
type AccessPointResolver struct {
	rsc *remoteStoreClient

	mu           sync.Mutex
	accessPoints map[string]cachedAccessPoint
}

type cachedAccessPoint struct {
	accessPoint *accesspoint.AccessPoint
	fetched     time.Time
}

var _ accesspoint.Resolver = (*AccessPointResolver)(nil)

func NewAccessPointResolver(serverURL *url.URL, apiToken string) *AccessPointResolver {
	return &AccessPointResolver{
		rsc:          &remoteStoreClient{baseURL: serverURL, apiToken: apiToken},
		accessPoints: map[string]cachedAccessPoint{},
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
	s.mu.Lock()
	cached, ok := s.accessPoints[id]
	s.mu.Unlock()
	if ok && time.Since(cached.fetched) < accessPointTTL {
		return cached.accessPoint, nil
	}

	var fetched remotestore.AccessPoint
	err := s.rsc.Get(ctx, requestInfo{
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

	s.mu.Lock()
	s.accessPoints[id] = cachedAccessPoint{accessPoint: accessPoint, fetched: time.Now()}
	s.mu.Unlock()
	return accessPoint, nil
}

func (s *AccessPointResolver) ResolveClient(ctx context.Context, accessPointID, clientID, secret string) (accesspoint.ClientExecutor, error) {
	var resolved remotestore.AccessPointClient
	err := s.rsc.Post(ctx, requestInfo{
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
	err := s.rsc.Get(ctx, requestInfo{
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
