package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/optional"
)

type McpConnectionStore struct {
	rsc                 *remoteStoreClient
	requestStore        mcp.QueueRequestStore
	sihRuntimeInfoStore mcp.SIHConnectionRuntimeInfoStore
	stdioExecutor       mcp.StdioExecutor
	httpRoundTripper    http.RoundTripper
}

var _ mcp.ConnectionStore = (*McpConnectionStore)(nil)

func NewMcpConnectionStore(
	serverURL *url.URL,
	apiKeyID string,
	apiKeySecret string,
	requestStore mcp.QueueRequestStore,
	sihRuntimeInfoStore mcp.SIHConnectionRuntimeInfoStore,
	stdioExecutor mcp.StdioExecutor,
	httpRoundTripper http.RoundTripper,
) *McpConnectionStore {
	return &McpConnectionStore{
		rsc: &remoteStoreClient{
			baseURL:      serverURL,
			apiKeyID:     apiKeyID,
			apiKeySecret: apiKeySecret,
		},
		requestStore:        requestStore,
		sihRuntimeInfoStore: sihRuntimeInfoStore,
		stdioExecutor:       stdioExecutor,
		httpRoundTripper:    httpRoundTripper,
	}
}

func (cs *McpConnectionStore) GetConnection(ctx context.Context, id string) (mcp.Connection, error) {
	path := fmt.Sprintf("/mcpconnections/%s", url.PathEscape(id))
	var connectionInfo remotestore.McpConnection
	if err := cs.rsc.Get(ctx, requestInfo{
		Path:   path,
		Target: &connectionInfo,
	}); err != nil {
		return nil, fmt.Errorf("error fetching connection: %w", err)
	}

	switch connectionInfo.TransportType {
	case remotestore.McpConnectionTransportTypeServerInitiatedHTTP:
		return mcp.NewServerInitiatedHTTPConnection(id, cs.requestStore, cs.sihRuntimeInfoStore), nil
	case remotestore.McpConnectionTransportTypeStdio:
		var ts remotestore.McpConnectionTransportStdio
		if err := json.Unmarshal(connectionInfo.TransportInfo, &ts); err != nil {
			return nil, fmt.Errorf("error unmarshalling stdio transport info: %w", err)
		}
		return mcp.NewStdioConnection(id, cs.stdioExecutor, ts.Command, ts.Arguments, ts.Environment), nil
	case remotestore.McpConnectionTransportTypeHTTP:
		var ts remotestore.McpConnectionTransportHTTP
		if err := json.Unmarshal(connectionInfo.TransportInfo, &ts); err != nil {
			return nil, fmt.Errorf("error unmarshalling http transport info: %w", err)
		}
		endpointURL, err := url.Parse(ts.URL)
		if err != nil {
			return nil, err
		}

		tokenStore := &oauthTokenStore{
			rsc:          cs.rsc,
			connectionID: id,
		}

		oauthClientInfoStore := &oauthClientInfoStore{
			rsc:          cs.rsc,
			connectionID: id,
		}

		var authFlow mcp.AuthFlow
		var user, password, headerName, headerValue string
		switch ts.AuthenticationType {
		case remotestore.McpConnectionAuthenticationTypeOAuthClientCredentials:
			authFlow = mcp.AuthFlowOAuthClientCredentials
		case remotestore.McpConnectionAuthenticationTypeOAuthAuthorizationCode:
			authFlow = mcp.AuthFlowOAuthAuthorizationCode
		case remotestore.McpConnectionAuthenticationTypeBasic:
			var basic remotestore.McpConnectionAuthenticationSettingsBasic
			if err := json.Unmarshal(ts.AuthenticationSettings, &basic); err != nil {
				return nil, fmt.Errorf("error unmarshalling basic authentication settings: %w", err)
			}
			user = basic.User
			password = basic.Password
			authFlow = mcp.AuthFlowBasic
		case remotestore.McpConnectionAuthenticationTypeHeaders:
			var headers remotestore.McpConnectionAuthenticationSettingsHeaders
			if err := json.Unmarshal(ts.AuthenticationSettings, &headers); err != nil {
				return nil, fmt.Errorf("error unmarshalling headers authentication settings: %w", err)
			}
			headerName = headers.Name
			headerValue = headers.Value
			authFlow = mcp.AuthFlowHeader
		}

		return mcp.NewStreamableHTTPConnection(
			id,
			endpointURL,
			authFlow,
			oauthClientInfoStore,
			tokenStore,
			cs.httpRoundTripper,
			user,
			password,
			headerName,
			headerValue,
		), nil
	default:
		return nil, fmt.Errorf("unknown transport type: %s", connectionInfo.TransportType)
	}
}

type oauthClientInfoStore struct {
	rsc          *remoteStoreClient
	connectionID string
}

func (s *oauthClientInfoStore) GetOAuthClientInfo(ctx context.Context) (*mcp.OAuthClientInfo, error) {
	path := fmt.Sprintf("/mcpconnections/%s/oauth_clientinfo", url.PathEscape(s.connectionID))

	var info remotestore.McpOAuthClientInfo
	if err := s.rsc.Get(ctx, requestInfo{
		Path:   path,
		Target: &info,
	}); err != nil {
		return nil, fmt.Errorf("error fetching oauth client info: %w", err)
	}

	return &mcp.OAuthClientInfo{
		ClientID:     info.ClientID,
		ClientSecret: info.ClientSecret,
		TokenURL:     info.TokenURL,
		Scopes:       info.Scopes,
		Expiry:       info.Expiry,
	}, nil
}

type oauthTokenStore struct {
	rsc          *remoteStoreClient
	connectionID string
}

func (s *oauthTokenStore) StoreOAuthToken(ctx context.Context, token *oauth2.Token) error {
	path := fmt.Sprintf("/mcpconnections/%s/oauth_token", url.PathEscape(s.connectionID))
	var exp optional.Optional[time.Time]
	if !token.Expiry.IsZero() {
		exp = optional.Of(token.Expiry)
	}
	msg := remotestore.McpOAuthToken{
		AccessToken:       token.AccessToken,
		RefreshToken:      token.RefreshToken,
		AccessTokenExpiry: exp,
	}
	return s.rsc.Post(ctx, requestInfo{
		Path: path,
	}, msg)
}

func (s *oauthTokenStore) GetOAuthToken(ctx context.Context) (*oauth2.Token, error) {
	path := fmt.Sprintf("/mcpconnections/%s/oauth_token", url.PathEscape(s.connectionID))
	var token remotestore.McpOAuthToken
	if err := s.rsc.Get(ctx, requestInfo{
		Path:   path,
		Target: &token,
	}); err != nil {
		return nil, fmt.Errorf("error fetching oauth token: %w", err)
	}
	var expiry time.Time

	if token.AccessTokenExpiry.HasValue() {
		expiry = token.AccessTokenExpiry.Value()
	}

	return &oauth2.Token{
		AccessToken:  token.AccessToken,
		TokenType:    "Bearer",
		Expiry:       expiry,
		RefreshToken: token.RefreshToken,
	}, nil
}
