package webhook

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/partite-ai/mesh/pkg/baseurl"
)

// The URL a handler sees is the one the sender used: the base URL mesh is
// reached at, a path prefix a proxy took off put back, and the path and query
// as they were escaped, so a signature over the URL checks.
func TestRequestURLIsTheURLTheSenderUsed(t *testing.T) {
	cases := []struct {
		base, target, want string
	}{
		{"https://public.example/", "/webhooks/abc?x=1", "https://public.example/webhooks/abc?x=1"},
		{"https://public.example/mesh/", "/webhooks/abc?x=1", "https://public.example/mesh/webhooks/abc?x=1"},
		{"https://public.example/mesh", "/webhooks/abc", "https://public.example/mesh/webhooks/abc"},
		{"https://public.example/mesh/", "/webhooks/a%2Fb?sig=a%2Bb&e=", "https://public.example/mesh/webhooks/a%2Fb?sig=a%2Bb&e="},
	}
	for _, tc := range cases {
		base, err := url.Parse(tc.base)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, tc.target, nil)
		if got := requestURL(baseurl.WithBaseURL(context.Background(), base), r); got != tc.want {
			t.Errorf("base %s, target %s: got %s, want %s", tc.base, tc.target, got, tc.want)
		}
	}
}
