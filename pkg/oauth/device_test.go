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
				if state, _, err := store.Status(t.Context(), info.ExchangeID); state != oauth.ExchangePending || err != nil {
					t.Fatalf("before the exchange's lifetime: state %v, err %v, want still polling", state, err)
				}

				time.Sleep(time.Second)
				synctest.Wait()
				state, message, err := store.Status(t.Context(), info.ExchangeID)
				if err != nil || state != oauth.ExchangeFailed || message != "the device code expired before it was authorized" {
					t.Errorf("at the exchange's lifetime: state %v, message %q, err %v; want it failed as expired", state, message, err)
				}
			})
		})
	}
}

// grantingProvider is a device-flow provider that answers the first poll with
// a token, and grants device codes with the polling interval interval.
type grantingProvider struct {
	interval string
}

func (p grantingProvider) RoundTrip(req *http.Request) (*http.Response, error) {
	body := `{"access_token":"t","token_type":"Bearer"}`
	if req.URL.Path == "/device" {
		body = `{"device_code":"d","user_code":"U","verification_uri":"https://example.com/device","interval":` + p.interval + `}`
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// A provider that asks for a polling interval that isn't positive is polled
// every 5 seconds, the RFC 8628 default, rather than taking the process down.
func TestADeviceFlowPollsADefaultIntervalWhenTheProviderGivesNoneThatWorks(t *testing.T) {
	for _, interval := range []string{"0", "-5"} {
		t.Run(interval, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := oauth.NewMemExchangeStore()
				defer store.Close()
				info, err := oauth.BeginDeviceAuthorization(t.Context(), &http.Client{Transport: grantingProvider{interval}}, store, &oauth.DeviceAuthRequest{
					TokenURL: "https://provider.example/token", DeviceAuthURL: "https://provider.example/device", ClientID: "c",
				})
				if err != nil {
					t.Fatal(err)
				}
				if info.Interval != 5*time.Second {
					t.Errorf("interval = %v, want 5s", info.Interval)
				}

				time.Sleep(5 * time.Second)
				synctest.Wait()
				if state, message, err := store.Status(t.Context(), info.ExchangeID); state != oauth.ExchangeCompleted || err != nil {
					t.Fatalf("after one interval: state %v, message %q, err %v; want the token granted", state, message, err)
				}
			})
		})
	}
}
