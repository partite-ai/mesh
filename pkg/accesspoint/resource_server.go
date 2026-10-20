package accesspoint

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/boundary"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/log"
)

// ResourceServer serves an API to callers through an access point, and the
// metadata that tells them where to get a token. It checks the caller's
// token, makes the caller the owner of what they create and the caller that
// boundaries check, and hands the request to the API with the access point's
// prefix taken off the path.
type ResourceServer struct {
	resolver Resolver
	verifier *Verifier

	// baseURL is the scheme and host access point URLs start with. When it is
	// nil they are taken from the request.
	baseURL *url.URL

	api http.Handler
}

func NewResourceServer(resolver Resolver, verifier *Verifier, baseURL *url.URL, api http.Handler) *ResourceServer {
	return &ResourceServer{resolver: resolver, verifier: verifier, baseURL: baseURL, api: api}
}

// Register adds the resource server's routes to mux.
func (s *ResourceServer) Register(mux *http.ServeMux) {
	// Under an access point the API keeps its own paths, so a client moves
	// from an API key to an access point by adding the access point's prefix.
	mux.HandleFunc("/access-points/{access_point_id}/{rest...}", s.serveAPI)
	mux.Handle("/access-points/", http.NotFoundHandler())

	mux.HandleFunc("GET /.well-known/oauth-protected-resource/access-points/{access_point_id}", s.serveMetadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/access-points/{access_point_id}/{rest...}", s.serveMetadata)
}

func (s *ResourceServer) serveAPI(w http.ResponseWriter, r *http.Request) {
	withAccessPoint(s.resolver, w, r, func(ctx context.Context, accessPoint *AccessPoint) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			s.challenge(w, r, "")
			return
		}
		caller, err := s.verifier.Verify(ctx, s.issuers(r, accessPoint), token, time.Now())
		if errors.Is(err, ErrInvalidToken) {
			log.Info(ctx, "access point token refused", "access_point_id", accessPoint.ID, "error", err)
			s.challenge(w, r, "invalid_token")
			return
		}
		if errors.Is(err, ErrIssuerUnreachable) {
			// The token may be good; the caller can try again once the
			// issuer can be reached, which mesh checks again after
			// keySetRetryAfter.
			log.Warn(ctx, "access point token not checked", "access_point_id", accessPoint.ID, "error", err)
			w.Header().Set("Retry-After", strconv.Itoa(int(keySetRetryAfter.Seconds())))
			http.Error(w, "the token's issuer can't be reached; try again later", http.StatusServiceUnavailable)
			return
		}
		if err != nil {
			log.Error(ctx, "failed to check access point token", "access_point_id", accessPoint.ID, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		ctx = convruntime.WithOwner(ctx, convruntime.Owner{
			AccessPointID: accessPoint.ID,
			Issuer:        caller.Issuer,
			Subject:       caller.Subject,
		})
		ctx = boundary.WithCaller(ctx, boundary.Caller{
			Kind:          boundary.CallerAccessPoint,
			AccessPointID: accessPoint.ID,
			Subject:       caller.Subject,
			Claims:        caller.Claims,
		})
		inward := r.Clone(ctx)
		// The path stays escaped, so an escaped slash stays inside its
		// segment: /access-points/{access_point_id}/rest becomes /rest.
		escaped := "/" + strings.SplitN(r.URL.EscapedPath(), "/", 4)[3]
		inward.URL.RawPath = escaped
		inward.URL.Path, _ = url.PathUnescape(escaped)
		inward.Header.Del("Authorization")
		s.api.ServeHTTP(w, inward)
	})
}

// issuers are the issuers whose tokens the access point accepts: its trusted
// issuers, and itself when it issues tokens to clients.
func (s *ResourceServer) issuers(r *http.Request, accessPoint *AccessPoint) []Issuer {
	if !accessPoint.IssuesTokens {
		return accessPoint.Issuers
	}
	self := AccessPointURL(publicBase(s.baseURL, r), accessPoint.ID)
	keys := SigningKeysKey(accessPoint.ID)
	return append([]Issuer{{Issuer: self, Audience: self, SigningKeys: &keys}}, accessPoint.Issuers...)
}

// challenge refuses a request without a usable token, pointing the client at
// the metadata that says where to get one.
func (s *ResourceServer) challenge(w http.ResponseWriter, r *http.Request, oauthError string) {
	metadataURL := publicBase(s.baseURL, r).JoinPath("/.well-known/oauth-protected-resource", r.URL.Path)
	value := fmt.Sprintf(`Bearer resource_metadata=%q`, metadataURL.String())
	if oauthError != "" {
		value += fmt.Sprintf(`, error=%q`, oauthError)
	}
	w.Header().Set("WWW-Authenticate", value)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

func (s *ResourceServer) serveMetadata(w http.ResponseWriter, r *http.Request) {
	withAccessPoint(s.resolver, w, r, func(ctx context.Context, accessPoint *AccessPoint) {
		self := AccessPointURL(publicBase(s.baseURL, r), accessPoint.ID)
		resource := self
		if rest := r.PathValue("rest"); rest != "" {
			resource += "/" + rest
		}
		var authorizationServers []string
		if accessPoint.AuthorizationServerURL != "" {
			authorizationServers = append(authorizationServers, accessPoint.AuthorizationServerURL)
		}
		if accessPoint.IssuesTokens {
			authorizationServers = append(authorizationServers, self)
		}
		writeJSON(ctx, w, http.StatusOK, map[string]any{
			"resource":                 resource,
			"authorization_servers":    authorizationServers,
			"bearer_methods_supported": []string{"header"},
		})
	})
}
