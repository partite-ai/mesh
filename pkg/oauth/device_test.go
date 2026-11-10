package oauth_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/partite-ai/mesh/pkg/oauth"
)

// pendingProvider is a device-flow provider whose user never authorizes. It
// grants a device code with the expiry expiresIn, none when empty, and answers
// every poll with authorization_pending.
type pendingProvider struct {
	expiresIn string
}

func (p pendingProvider) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := http.StatusBadRequest, `{"error":"authorization_pending"}`
	if req.URL.Path == "/device" {
		status, body = http.StatusOK, `{"device_code":"d","user_code":"U","verification_uri":"https://example.com/device","interval":1`+p.expiresIn+`}`
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// A device flow the user never authorizes fails once the store would no
// longer keep the exchange, when the provider gives no expiry or a later one.
func TestADeviceFlowStopsWhenItsExchangeWouldExpire(t *testing.T) {
	for name, expiresIn := range map[string]string{
		"no expiry":       "",
		"a longer expiry": `,"expires_in":86400`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := oauth.NewMemExchangeStore()
				defer store.Close()
				info, err := oauth.BeginDeviceAuthorization(t.Context(), &http.Client{Transport: pendingProvider{expiresIn}}, store, &oauth.DeviceAuthRequest{
					TokenURL: "https://provider.example/token", DeviceAuthURL: "https://provider.example/device", ClientID: "c",
				})
				if err != nil {
					t.Fatal(err)
				}

				time.Sleep(store.ExchangeLifetime() - time.Second)
				synctest.Wait()
				if done, _, err := store.Status(t.Context(), info.ExchangeID); done || err != nil {
					t.Fatalf("before the exchange's lifetime: done %v, err %v, want still polling", done, err)
				}

				time.Sleep(time.Second)
				synctest.Wait()
				done, message, err := store.Status(t.Context(), info.ExchangeID)
				if err != nil || !done || message != "the device code expired before it was authorized" {
					t.Errorf("at the exchange's lifetime: done %v, message %q, err %v; want it failed as expired", done, message, err)
				}
			})
		})
	}
}
