package accesspoint

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/log"
)

// AccessPointURL is the URL an access point is reached at, which is also the
// iss and aud of the tokens it issues.
func AccessPointURL(baseURL *url.URL, accessPointID string) string {
	return baseURL.JoinPath("access-points", accessPointID).String()
}

// publicBase is baseURL, or when it is nil the scheme and host of r.
func publicBase(baseURL *url.URL, r *http.Request) *url.URL {
	if baseURL != nil {
		return baseURL
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return &url.URL{Scheme: scheme, Host: r.Host}
}

// withAccessPoint runs fn in the context of the access point the request
// names.
func withAccessPoint(resolver Resolver, w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, accessPoint *AccessPoint)) {
	exec, err := resolver.ResolveAccessPoint(r.Context(), r.PathValue("access_point_id"))
	if errors.Is(err, ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Error(r.Context(), "failed to resolve access point", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	exec(r.Context(), fn)
}

func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	body := map[string]string{"error": code}
	if description != "" {
		body["error_description"] = description
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeJSON(ctx context.Context, w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.LogAttrs(ctx, slog.LevelInfo, "failed to write response", slog.Any("error", err))
	}
}
