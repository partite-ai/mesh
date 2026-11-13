package baseurl

import (
	"context"
	"net/http"
	"net/url"
)

type baseURLKeyType struct{}

var baseURLKey = baseURLKeyType{}

func WithBaseURL(ctx context.Context, baseURL *url.URL) context.Context {
	return context.WithValue(ctx, baseURLKey, baseURL)
}

func BaseURL(ctx context.Context) *url.URL {
	val, ok := ctx.Value(baseURLKey).(*url.URL)
	if !ok {
		return nil
	}
	return val
}

// BaseURLMiddleware gives each request the base URL the API is reached at,
// which every URL mesh hands out starts with. A configured publicBaseURL is
// the base of every request. Without one, the base is the request's host,
// over https when the request came over TLS or a proxy in front of mesh says
// with X-Forwarded-Proto that it did.
func BaseURLMiddleware(publicBaseURL *url.URL, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		baseURL := publicBaseURL
		if baseURL == nil {
			proto := "http"
			if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
				proto = "https"
			}
			baseURL = &url.URL{Scheme: proto, Host: r.Host, Path: "/"}
		}
		next.ServeHTTP(w, r.WithContext(WithBaseURL(r.Context(), baseURL)))
	})
}
