package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/oauth2"
)

// DeviceAuthRequest is the input to BeginDeviceAuthorization. The TokenURL,
// DeviceAuthURL, ClientID, and optionally ClientSecret + Scopes come from
// wherever the caller obtains them (e.g. a particle's manifest or an MCP
// discovery doc).
type DeviceAuthRequest struct {
	TokenURL      string
	DeviceAuthURL string
	ClientID      string
	ClientSecret  string
	Scopes        []string
}

// DeviceAuthInfo is what the caller surfaces to the user so they can complete
// the device-authorization flow on another device.
type DeviceAuthInfo struct {
	// ExchangeID is mesh's internal identifier for the pending exchange.
	// Callers poll Status/Consume with this.
	ExchangeID string

	// UserCode is the human-typed code (e.g. "ABCD-EFGH").
	UserCode string

	// VerificationURI is the URL the user opens on another device.
	VerificationURI string

	// VerificationURIComplete embeds the user code in the URL when the
	// provider supports it. Useful for QR codes.
	VerificationURIComplete string

	// ExpiresAt is when the device code expires; the poller stops then.
	ExpiresAt time.Time

	// Interval is the minimum polling interval the provider requested.
	Interval time.Duration
}

// BeginDeviceAuthorization performs the RFC 8628 device authorization request,
// stores a pending Exchange (so callers can later Consume it), and starts a
// background goroutine that polls the token endpoint until the provider
// grants the token, denies it, or the device code expires. Polling stops when
// the store would no longer keep the exchange, whatever the provider says
// about the device code, since a result after that could not be stored.
//
// The poller writes to the ExchangeStore via Complete or Fail when it
// resolves. Subsequent calls to ExchangeStore.Status / Consume will see the
// outcome.
//
// httpClient makes every request to the provider, the polls included.
func BeginDeviceAuthorization(
	ctx context.Context,
	httpClient *http.Client,
	store ExchangeStore,
	req *DeviceAuthRequest,
) (*DeviceAuthInfo, error) {
	if req.TokenURL == "" {
		return nil, errors.New("oauth: BeginDeviceAuthorization: TokenURL is required")
	}
	if req.DeviceAuthURL == "" {
		return nil, errors.New("oauth: BeginDeviceAuthorization: DeviceAuthURL is required")
	}

	cfg := &oauth2.Config{
		ClientID:     req.ClientID,
		ClientSecret: req.ClientSecret,
		Endpoint: oauth2.Endpoint{
			TokenURL:      req.TokenURL,
			DeviceAuthURL: req.DeviceAuthURL,
		},
		Scopes: req.Scopes,
	}

	resp, err := cfg.DeviceAuth(context.WithValue(ctx, oauth2.HTTPClient, httpClient))
	if err != nil {
		return nil, fmt.Errorf("device authorization request: %w", WithoutResponseBody(err))
	}

	pollUntil := time.Now().Add(store.ExchangeLifetime())
	exchangeID, err := store.Store(ctx, &Exchange{
		TokenURL:     req.TokenURL,
		ClientID:     req.ClientID,
		ClientSecret: req.ClientSecret,
		Scopes:       req.Scopes,
	})
	if err != nil {
		return nil, fmt.Errorf("store exchange: %w", err)
	}

	if resp.Expiry.IsZero() || resp.Expiry.After(pollUntil) {
		resp.Expiry = pollUntil
	}
	// An interval that isn't positive gets the RFC 8628 default of 5 seconds.
	// The provider chooses it, and polling with a negative one panics.
	if resp.Interval <= 0 {
		resp.Interval = 5
	}

	// Detached context for the poller — request cancellation shouldn't
	// terminate the in-flight flow (the user may take minutes to authorize
	// on another device). DeviceAccessToken stops polling at resp.Expiry.
	go pollDeviceAccessToken(httpClient, cfg, store, exchangeID, resp)

	return &DeviceAuthInfo{
		ExchangeID:              exchangeID,
		UserCode:                resp.UserCode,
		VerificationURI:         resp.VerificationURI,
		VerificationURIComplete: resp.VerificationURIComplete,
		ExpiresAt:               resp.Expiry,
		Interval:                time.Duration(resp.Interval) * time.Second,
	}, nil
}

func pollDeviceAccessToken(httpClient *http.Client, cfg *oauth2.Config, store ExchangeStore, exchangeID string, resp *oauth2.DeviceAuthResponse) {
	ctx := context.Background()
	token, err := cfg.DeviceAccessToken(context.WithValue(ctx, oauth2.HTTPClient, httpClient), resp)
	if errors.Is(err, context.DeadlineExceeded) {
		_ = store.Fail(ctx, exchangeID, "the device code expired before it was authorized")
		return
	}
	if err != nil {
		_ = store.Fail(ctx, exchangeID, WithoutResponseBody(err).Error())
		return
	}
	_ = store.Complete(ctx, exchangeID, token)
}
