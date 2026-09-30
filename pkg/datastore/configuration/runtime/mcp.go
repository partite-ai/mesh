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
	relaySessionStore    mcp.RelaySessionStore
	tunnelStore          *McpTunnelStore
	roundTripper         http.RoundTripper
}

var _ mcp.ConnectionStore = (*McpConnectionStore)(nil)
var _ mcp.StreamableHTTPConfigStore = (*McpConnectionStore)(nil)

func NewMcpConnectionStore(
	db *tx.DB,
	requestStore mcp.QueueRequestStore,
	relaySessionStore mcp.RelaySessionStore,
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
		relaySessionStore:    relaySessionStore,
		tunnelStore:          NewMcpTunnelStore(db),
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
	case *configuration.McpConnectionTransportTunnel:
		return mcp.NewTunnelConnection(id, cs.requestStore, cs.relaySessionStore, cs.tunnelStore), nil
	case *configuration.McpConnectionTransportHTTP:
		config, err := cs.streamableHTTPConfig(ctx, id, connectionID, ct)
		if err != nil {
			return nil, err
		}
		return mcp.NewStreamableHTTPConnection(*config), nil
	default:
		return nil, fmt.Errorf("unknown transport type: %s", connection.Transport)
	}
}

// sessionCredentialTx is how a live MCP session reads and writes its own
// credentials.
//
// These stores are called by the transport, from the context the session was opened
// with, which outlives the request that opened it: the MCP SDK keeps that context for
// the life of the connection, values and all. Joining the transaction it names would
// mean joining one that has very likely committed, so each of these calls opens its
// own.
var sessionCredentialTx = &tx.Opts{ForceNewTransaction: true}

type oauthClientInfoStore struct {
	db                   *tx.DB
	mcpConnectionQueries configuration.McpConnectionQueries
	connectionID         configuration.McpConnectionID
}

func (s *oauthClientInfoStore) GetOAuthClientInfo(ctx context.Context) (*mcp.OAuthClientInfo, error) {
	ctx, commit, done, err := s.db.TransactionCtx(ctx, sessionCredentialTx)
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
	ctx, commit, done, err := s.db.TransactionCtx(ctx, sessionCredentialTx)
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
	ctx, commit, done, err := s.db.TransactionCtx(ctx, sessionCredentialTx)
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

// GetStreamableHTTPConfig returns the configuration behind a stored HTTP
// connection, so a caller can test a variation of it without rebuilding the
// credential storage it depends on.
func (cs *McpConnectionStore) GetStreamableHTTPConfig(ctx context.Context, id string) (*mcp.StreamableHTTPConfig, error) {
	connectionID, err := common.ParseID[configuration.McpConnection](id)
	if err != nil {
		return nil, err
	}
	connection, err := cs.mcpConnectionQueries.GetMcpConnectionByID(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	transport, ok := connection.Transport.(*configuration.McpConnectionTransportHTTP)
	if !ok {
		return nil, fmt.Errorf("connection %s does not use an HTTP transport", id)
	}
	return cs.streamableHTTPConfig(ctx, id, connectionID, transport)
}

// streamableHTTPConfig assembles the connection configuration, including the
// credential stores that read this connection's secrets from the database.
func (cs *McpConnectionStore) streamableHTTPConfig(
	ctx context.Context,
	id string,
	connectionID configuration.McpConnectionID,
	transport *configuration.McpConnectionTransportHTTP,
) (*mcp.StreamableHTTPConfig, error) {
	endpointURL, err := url.Parse(transport.URL)
	if err != nil {
		return nil, err
	}

	config := &mcp.StreamableHTTPConfig{
		ID:       id,
		Endpoint: endpointURL,
		// The stored configuration, so its transport may be kept open between
		// uses. A configuration assembled for one operation is not.
		Poolable: true,
		ClientInfoStore: &oauthClientInfoStore{
			db:                   cs.db,
			mcpConnectionQueries: cs.mcpConnectionQueries,
			connectionID:         connectionID,
		},
		TokenStore: &oauthTokenStore{
			db:                   cs.db,
			mcpConnectionQueries: cs.mcpConnectionQueries,
			connectionID:         connectionID,
		},
		RoundTripper: cs.roundTripper,
		Headers:      httpHeaders(transport.Headers),
	}

	switch transport.AuthenticationType {
	case configuration.McpConnectionAuthenticationTypeOAuthClientCredentials:
		config.AuthFlow = mcp.AuthFlowOAuthClientCredentials
	case configuration.McpConnectionAuthenticationTypeOAuthAuthorizationCode:
		config.AuthFlow = mcp.AuthFlowOAuthAuthorizationCode
	case configuration.McpConnectionAuthenticationTypeBasic:
		basic, err := cs.mcpConnectionQueries.GetMcpConnectionBasicCredentials(ctx, connectionID)
		if err != nil {
			return nil, fmt.Errorf("error retrieving basic authentication credentials: %w", err)
		}
		config.AuthFlow = mcp.AuthFlowBasic
		config.Username = basic.User
		config.Password = basic.Password
	case configuration.McpConnectionAuthenticationTypeHeaders:
		headers, err := cs.mcpConnectionQueries.GetMcpConnectionHeaderCredentials(ctx, connectionID)
		if err != nil {
			return nil, fmt.Errorf("error retrieving header authentication credentials: %w", err)
		}
		config.AuthFlow = mcp.AuthFlowHeader
		config.HeaderName = headers.Name
		config.HeaderValue = headers.Value
	}

	return config, nil
}

// httpHeaders converts a connection's configured headers for the transport.
func httpHeaders(configured []configuration.McpConnectionHTTPHeader) []mcp.HTTPHeader {
	if len(configured) == 0 {
		return nil
	}
	headers := make([]mcp.HTTPHeader, 0, len(configured))
	for _, header := range configured {
		headers = append(headers, mcp.HTTPHeader{Name: header.Name, Value: header.Value})
	}
	return headers
}
