package runtime

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/authz"
	"github.com/partite-ai/mesh/pkg/remotestore"
)

type APIKeyResolver struct {
	rsc *remoteStoreClient
}

func NewAPIKeyResolver(
	serverURL *url.URL,
	apiKeyID string,
	apiKeySecret string,
) *APIKeyResolver {
	return &APIKeyResolver{
		rsc: &remoteStoreClient{
			baseURL:      serverURL,
			apiKeyID:     apiKeyID,
			apiKeySecret: apiKeySecret,
		},
	}
}

func (r *APIKeyResolver) GetAPIKeyExecutorByKid(ctx context.Context, kid string) (authz.APIKeyExecutor, error) {
	var apiKeyInfo remotestore.APIKeyInfo
	err := r.rsc.Get(ctx, requestInfo{
		Path:   "/apikeys/" + url.PathEscape(kid),
		Target: &apiKeyInfo,
	})

	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return nil, fmt.Errorf("API key %s not found: %w", kid, sql.ErrNoRows)
	}
	if err != nil {
		return nil, err
	}

	decodedHash, err := base64.StdEncoding.DecodeString(apiKeyInfo.SecretHash)
	if err != nil {
		return nil, err
	}

	scopes := make([]authz.Scope, len(apiKeyInfo.Scopes))
	for i, scope := range apiKeyInfo.Scopes {
		scopes[i] = authz.Scope(scope)
	}
	return func(ctx context.Context, f func(ctx context.Context, hash []byte, scopes []authz.Scope)) {
		f(ctx, decodedHash, scopes)
	}, nil
}
