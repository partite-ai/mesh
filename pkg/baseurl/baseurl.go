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

func BaseURLMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proto := "http"
		if r.TLS != nil {
			proto = "https"
		}
		baseURL := &url.URL{
			Scheme: proto,
			Host:   r.Host,
			Path:   "/",
		}
		next.ServeHTTP(w, r.WithContext(WithBaseURL(r.Context(), baseURL)))
	})
}
