// Authorization server discovery for MCP endpoints: RFC 9728 protected resource
// metadata, located from a WWW-Authenticate challenge or the well-known path,
// then RFC 8414 or OpenID Connect authorization server metadata.
package mcp

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/oauth"
)

// AuthURLs describes the authorization server protecting an MCP endpoint,
// discovered through RFC 9728 protected resource metadata and RFC 8414
// authorization server metadata.
type AuthURLs struct {
	AuthorizationEndpoint string
	TokenEndpoint         string
	RegistrationEndpoint  string

	// Issuer identifies the authorization server. It is recorded with the
	// pending exchange so the redirect's RFC 9207 `iss` can be checked before
	// the authorization code is redeemed.
	Issuer string

	// IssParameterSupported mirrors the authorization server's
	// authorization_response_iss_parameter_supported metadata.
	IssParameterSupported bool

	// Resource is the canonical URI of the MCP server, sent as the RFC 8707
	// `resource` parameter so the issued token is audience-bound to it.
	Resource string

	// Scopes are the scopes the resource says it requires, taken from the
	// WWW-Authenticate challenge when present and from scopes_supported
	// otherwise.
	Scopes []string

	// ClientIDMetadataSupported reports whether the authorization server accepts
	// a URL as the client_id, per OAuth Client ID Metadata Documents.
	ClientIDMetadataSupported bool

	// TokenEndpointAuthMethod is how the server said it accepts client
	// credentials at its token endpoint. Empty leaves it to be detected.
	TokenEndpointAuthMethod string
}

// GetAuthURLs discovers the authorization server for an MCP endpoint. The
// endpoint names its metadata document in a WWW-Authenticate challenge; failing
// that the well-known location is used. The authorization server it points at
// may live on a different origin and under a path, which is why discovery goes
// through the metadata documents rather than being derived from the MCP URL.
func (c *OAuthClient) GetAuthURLs(ctx context.Context, targetURL *url.URL) (*AuthURLs, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	resource := canonicalResourceURI(targetURL)

	metadataURL, scopes := c.challengeMetadata(ctx, targetURL)
	if metadataURL == "" {
		metadataURL = protectedResourceMetadataURL(targetURL)
	}

	var issuer string
	prm, matchedResource := c.readResourceMetadata(ctx, targetURL, metadataURL)
	if prm != nil {
		resource = matchedResource
		if len(prm.AuthorizationServers) > 0 {
			issuer = prm.AuthorizationServers[0]
		}
		if len(scopes) == 0 {
			scopes = prm.ScopesSupported
		}
	}

	if issuer == "" {
		// Servers that publish no resource metadata predate RFC 9728; assume the
		// authorization server sits at the root of the MCP endpoint's origin.
		issuer = strings.TrimSuffix(authBaseURL(targetURL).String(), "/")
	}

	asm, err := auth.GetAuthServerMetadata(ctx, issuer, c.httpClient)
	if err != nil {
		log.Debug(ctx, "failed to read authorization server metadata", "issuer", issuer, "error", err)
	}
	if asm == nil {
		// Last resort: the endpoint layout mesh assumed before it discovered
		// metadata at all. Keeps servers that publish neither document working.
		log.Debug(ctx, "falling back to assumed authorization endpoints", "issuer", issuer)
		base := authBaseURL(targetURL)
		return &AuthURLs{
			AuthorizationEndpoint: base.JoinPath("/authorize").String(),
			TokenEndpoint:         base.JoinPath("/token").String(),
			RegistrationEndpoint:  base.JoinPath("/register").String(),
			Resource:              resource,
			Scopes:                scopes,
		}, nil
	}

	return &AuthURLs{
		AuthorizationEndpoint:     asm.AuthorizationEndpoint,
		TokenEndpoint:             asm.TokenEndpoint,
		RegistrationEndpoint:      asm.RegistrationEndpoint,
		Issuer:                    asm.Issuer,
		IssParameterSupported:     asm.AuthorizationResponseIssParameterSupported,
		Resource:                  resource,
		Scopes:                    scopes,
		ClientIDMetadataSupported: asm.ClientIDMetadataDocumentSupported,
		TokenEndpointAuthMethod:   oauth.PreferredTokenEndpointAuthMethod(asm.TokenEndpointAuthMethodsSupported),
	}, nil
}

// challengeMetadata sends an unauthenticated request so a protected server can
// name its metadata document and the scopes it needs. Both are optional: RFC
// 9728 allows a client to go straight to the well-known location.
func (c *OAuthClient) challengeMetadata(ctx context.Context, targetURL *url.URL) (metadataURL string, scopes []string) {
	body, err := encodeInitializeRequest(generateRequestID())
	if err != nil {
		return "", nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL.String(), bytes.NewReader(body))
	if err != nil {
		return "", nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		log.Debug(ctx, "failed to probe MCP endpoint for an auth challenge", "error", err)
		return "", nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		return "", nil
	}

	challenges, err := oauthex.ParseWWWAuthenticate(resp.Header.Values("WWW-Authenticate"))
	if err != nil {
		log.Debug(ctx, "failed to parse WWW-Authenticate", "error", err)
		return "", nil
	}
	for _, challenge := range challenges {
		if challenge.Scheme != "bearer" {
			continue
		}
		if value := challenge.Params["resource_metadata"]; value != "" {
			metadataURL = value
		}
		if value := challenge.Params["scope"]; value != "" {
			scopes = strings.Fields(value)
		}
	}
	return metadataURL, scopes
}

// readResourceMetadata fetches the resource's metadata document. The identifier
// the client uses has to match the one the document declares exactly, and
// servers disagree on whether a trailing slash belongs to it, so both forms are
// tried. Returns the document and the identifier that matched.
func (c *OAuthClient) readResourceMetadata(ctx context.Context, targetURL *url.URL, challengeURL string) (*oauthex.ProtectedResourceMetadata, string) {
	resources := []string{canonicalResourceURI(targetURL)}
	if alternate := toggleTrailingSlash(resources[0]); alternate != "" {
		resources = append(resources, alternate)
	}

	metadataURLs := make([]string, 0, 3)
	if challengeURL != "" {
		metadataURLs = append(metadataURLs, challengeURL)
	}
	for _, resource := range resources {
		parsed, err := url.Parse(resource)
		if err != nil {
			continue
		}
		if candidate := protectedResourceMetadataURL(parsed); !slices.Contains(metadataURLs, candidate) {
			metadataURLs = append(metadataURLs, candidate)
		}
	}

	var lastErr error
	for _, metadataURL := range metadataURLs {
		for _, resource := range resources {
			prm, err := oauthex.GetProtectedResourceMetadata(ctx, metadataURL, resource, c.httpClient)
			if err != nil {
				lastErr = err
				continue
			}
			if prm != nil {
				return prm, resource
			}
		}
	}
	if lastErr != nil {
		log.Debug(ctx, "no protected resource metadata", "endpoint", targetURL.String(), "error", lastErr)
	}
	return nil, resources[0]
}

// protectedResourceMetadataURL builds the RFC 9728 well-known location for a
// resource, inserting the resource's path so that several MCP servers can be
// hosted on one origin.
func protectedResourceMetadataURL(targetURL *url.URL) string {
	metadataURL := *targetURL
	metadataURL.RawQuery = ""
	metadataURL.Fragment = ""

	if path := strings.TrimPrefix(targetURL.Path, "/"); path != "" {
		metadataURL.Path = "/.well-known/oauth-protected-resource/" + path
	} else {
		metadataURL.Path = "/.well-known/oauth-protected-resource"
	}
	return metadataURL.String()
}

// canonicalResourceURI renders the RFC 8707 resource identifier for an MCP
// endpoint: lowercase scheme and host, no query, no fragment. The path is left
// as configured, including any trailing slash, because a server may treat the
// slash as part of its identity and the identifier has to match the one its
// metadata document declares.
func canonicalResourceURI(targetURL *url.URL) string {
	resource := *targetURL
	resource.Scheme = strings.ToLower(resource.Scheme)
	resource.Host = strings.ToLower(resource.Host)
	resource.RawQuery = ""
	resource.Fragment = ""
	return resource.String()
}

// toggleTrailingSlash returns the other trailing-slash form of a resource
// identifier, or "" when there is no meaningful alternative.
func toggleTrailingSlash(resource string) string {
	parsed, err := url.Parse(resource)
	if err != nil || parsed.Path == "" || parsed.Path == "/" {
		return ""
	}
	if strings.HasSuffix(resource, "/") {
		return strings.TrimSuffix(resource, "/")
	}
	return resource + "/"
}
