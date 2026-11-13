package mcp

import (
	"encoding/json"
	"net/http"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/log"
)

// clientIDMetadataDocument is this deployment's OAuth client metadata, as
// described by OAuth Client ID Metadata Documents
// (draft-ietf-oauth-client-id-metadata-document). An authorization server
// fetches it from the URL used as the client_id, so the document's client_id
// must equal the URL it is served from.
type clientIDMetadataDocument struct {
	ClientID                string   `json:"client_id"`
	ClientName              string   `json:"client_name,omitempty"`
	ClientURI               string   `json:"client_uri,omitempty"`
	LogoURI                 string   `json:"logo_uri,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	ApplicationType         string   `json:"application_type"`
}

// ClientIDMetadataConfig describes the document a deployment publishes.
type ClientIDMetadataConfig struct {
	// MetadataURL is the absolute HTTPS URL this document is served from. It is
	// also the client_id, so it must match what an authorization server was
	// given in the authorization request.
	MetadataURL string
	// ClientName is shown to users on the authorization server's consent screen.
	ClientName string
	// LogoURI is optional and shown alongside ClientName.
	LogoURI string
	// CallbackPath is the path the authorization-code flow sends as its
	// redirect_uri. It has to be the same value the flow uses, or an
	// authorization server will reject the redirect.
	CallbackPath string
}

// NewClientIDMetadataHandler serves the deployment's client metadata document.
// The redirect URI and client URI are derived from the request's base URL, as
// the authorization request derives its own, so the two match. It needs the
// request's base URL, which the server sets for every request.
func NewClientIDMetadataHandler(config ClientIDMetadataConfig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := baseurl.BaseURL(r.Context())

		document := clientIDMetadataDocument{
			ClientID:                config.MetadataURL,
			ClientName:              config.ClientName,
			LogoURI:                 config.LogoURI,
			RedirectURIs:            []string{base.JoinPath(config.CallbackPath).String()},
			GrantTypes:              []string{"authorization_code", "refresh_token"},
			ResponseTypes:           []string{"code"},
			TokenEndpointAuthMethod: "none",
			ApplicationType:         "web",
			ClientURI:               base.String(),
		}

		w.Header().Set("Content-Type", "application/json")
		// Authorization servers refetch this; let them cache it briefly.
		w.Header().Set("Cache-Control", "public, max-age=300")
		if err := json.NewEncoder(w).Encode(document); err != nil {
			log.Error(r.Context(), "failed to write client ID metadata document", "error", err)
		}
	})
}
