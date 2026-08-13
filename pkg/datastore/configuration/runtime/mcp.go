package runtime

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/optional"
)

type McpConnectionStore struct {
	db                   *tx.DB
	mcpConnectionQueries configuration.McpConnectionQueries
	requestStore         mcp.QueueRequestStore
	sihRuntimeInfoStore  mcp.SIHConnectionRuntimeInfoStore
	stdioExecutor        mcp.StdioExecutor
	roundTripper         http.RoundTripper
}

var _ mcp.ConnectionStore = (*McpConnectionStore)(nil)

func NewMcpConnectionStore(
	db *tx.DB,
	requestStore mcp.QueueRequestStore,
	sihRuntimeInfoStore mcp.SIHConnectionRuntimeInfoStore,
	stdioExecutor mcp.StdioExecutor,
	roundTripper http.RoundTripper,
) *McpConnectionStore {
	mcpConnectionQueries := configuration.NewMcpConnectionQueries(db)
	if roundTripper == nil {
		roundTripper = http.DefaultTransport
	}
	return &McpConnectionStore{
		db:                   db,
		mcpConnectionQueries: mcpConnectionQueries,
		requestStore:         requestStore,
		sihRuntimeInfoStore:  sihRuntimeInfoStore,
		stdioExecutor:        stdioExecutor,
		roundTripper:         roundTripper,
	}
}

func (cs *McpConnectionStore) GetConnection(ctx context.Context, id string) (mcp.Connection, error) {
	connectionID, err := common.ParseID[configuration.McpConnection](id)
	if err != nil {
		return nil, err
	}
	connection, err := cs.mcpConnectionQueries.GetMcpConnectionByID(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	switch ct := connection.Transport.(type) {
	case *configuration.McpConnectionTransportServerInitiatedHTTP:
		return mcp.NewServerInitiatedHTTPConnection(id, cs.requestStore, cs.sihRuntimeInfoStore), nil
	case *configuration.McpConnectionTransportStdio:
		return mcp.NewStdioConnection(id, cs.stdioExecutor, ct.Command, ct.Arguments, ct.Environment), nil
	case *configuration.McpConnectionTransportHTTP:
		endpointURL, err := url.Parse(ct.URL)
		if err != nil {
			return nil, err
		}

		tokenStore := &oauthTokenStore{
			db:                   cs.db,
			mcpConnectionQueries: cs.mcpConnectionQueries,
			connectionID:         connectionID,
		}

		oauthClientInfoStore := &oauthClientInfoStore{
			db:                   cs.db,
			mcpConnectionQueries: cs.mcpConnectionQueries,
			connectionID:         connectionID,
		}

		var authFlow mcp.AuthFlow
		var user, password, headerName, headerValue string
		switch ct.AuthenticationType {
		case configuration.McpConnectionAuthenticationTypeOAuthClientCredentials:
			authFlow = mcp.AuthFlowOAuthClientCredentials
		case configuration.McpConnectionAuthenticationTypeOAuthAuthorizationCode:
			authFlow = mcp.AuthFlowOAuthAuthorizationCode
		case configuration.McpConnectionAuthenticationTypeBasic:
			basic, err := cs.mcpConnectionQueries.GetMcpConnectionBasicCredentials(ctx, connectionID)
			if err != nil {
				return nil, fmt.Errorf("error retrieving basic authentication credentials: %w", err)
			}
			user = basic.User
			password = basic.Password
			authFlow = mcp.AuthFlowBasic
		case configuration.McpConnectionAuthenticationTypeHeaders:
			headers, err := cs.mcpConnectionQueries.GetMcpConnectionHeaderCredentials(ctx, connectionID)
			if err != nil {
				return nil, fmt.Errorf("error retrieving header authentication credentials: %w", err)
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
			cs.roundTripper,
			user,
			password,
			headerName,
			headerValue,
		), nil
	default:
		return nil, fmt.Errorf("unknown transport type: %s", connection.Transport)
	}
}

type oauthClientInfoStore struct {
	db                   *tx.DB
	mcpConnectionQueries configuration.McpConnectionQueries
	connectionID         configuration.McpConnectionID
}

func (s *oauthClientInfoStore) GetOAuthClientInfo(ctx context.Context) (*mcp.OAuthClientInfo, error) {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error starting transaction", slog.Any("error", err))
		return nil, err
	}
	defer done()

	info, err := s.mcpConnectionQueries.GetMcpConnectionOAuthClient(ctx, s.connectionID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil // No OAuth client info found
		}
		log.LogAttrs(ctx, slog.LevelError, "error getting oauth client info", slog.Any("error", err))
		return nil, err
	}

	return &mcp.OAuthClientInfo{
		ClientID:     info.ClientID,
		ClientSecret: info.ClientSecret,
		TokenURL:     info.TokenURL,
		Scopes:       info.Scopes,
		Expiry:       info.ClientExpiry,
	}, commit()
}

type oauthTokenStore struct {
	db                   *tx.DB
	mcpConnectionQueries configuration.McpConnectionQueries
	connectionID         configuration.McpConnectionID
}

func (s *oauthTokenStore) StoreOAuthToken(ctx context.Context, token *oauth2.Token) error {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error starting transaction", slog.Any("error", err))
		return err
	}
	defer done()

	var expiry optional.Optional[time.Time]
	if !token.Expiry.IsZero() {
		expiry = optional.Of(token.Expiry)
	} else {
		expiry = optional.Nil[time.Time]()
	}
	err = s.mcpConnectionQueries.SetMcpConnectionOAuthTokens(ctx, s.connectionID, &configuration.McpConnectionOAuthTokens{
		AccessToken:       token.AccessToken,
		RefreshToken:      token.RefreshToken,
		AccessTokenExpiry: expiry,
	})
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error storing oauth token", slog.Any("error", err))
		return err
	}
	return commit()
}

func (s *oauthTokenStore) GetOAuthToken(ctx context.Context) (*oauth2.Token, error) {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, nil)
	if err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error starting transaction", slog.Any("error", err))
		return nil, err
	}
	defer done()

	tokens, err := s.mcpConnectionQueries.GetMcpConnectionOAuthTokens(ctx, s.connectionID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil // No OAuth token found
		}
		log.LogAttrs(ctx, slog.LevelError, "error getting oauth token", slog.Any("error", err))
		return nil, err
	}

	var expiry time.Time
	if tokens.AccessTokenExpiry.HasValue() {
		expiry = tokens.AccessTokenExpiry.Value()
	} else {
		expiry = time.Time{} // Zero value for expiry if not set
	}

	token := &oauth2.Token{
		AccessToken:  tokens.AccessToken,
		RefreshToken: tokens.RefreshToken,
		Expiry:       expiry,
	}

	return token, commit()
}
