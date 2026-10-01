package google

import (
	"errors"
	"fmt"

	"cloud.google.com/go/auth/credentials"
)

type ModelProviderConfig struct {
	Gemini *GeminiApiConfig `json:"gemini,omitempty"`
	Vertex *VertexConfig    `json:"vertex,omitempty"`
}

type GeminiApiConfig struct {
	ApiKey string `json:"apiKey"`
}

type VertexConfig struct {
	ProjectID         string `json:"projectId"`
	Location          string `json:"location"`
	ServiceAccountKey string `json:"serviceAccountKey"`
}

// Validate requires exactly one backend with its fields filled. For Vertex
// it also parses the service account key with the call newClient makes, so
// a key that cannot build a token source fails here, as a validation error,
// and not at the first request. The call makes no request.
func (c *ModelProviderConfig) Validate() error {
	switch {
	case c.Gemini == nil && c.Vertex == nil:
		return errors.New("one of gemini or vertex is required")
	case c.Gemini != nil && c.Vertex != nil:
		return errors.New("gemini and vertex cannot both be set")
	case c.Gemini != nil:
		if c.Gemini.ApiKey == "" {
			return errors.New("gemini.apiKey is empty")
		}
	default:
		if c.Vertex.ProjectID == "" {
			return errors.New("vertex.projectId is empty")
		}
		if c.Vertex.Location == "" {
			return errors.New("vertex.location is empty")
		}
		if c.Vertex.ServiceAccountKey == "" {
			return errors.New("vertex.serviceAccountKey is empty")
		}
		if _, err := credentials.DetectDefault(&credentials.DetectOptions{
			Scopes:          []string{"https://www.googleapis.com/auth/cloud-platform"},
			CredentialsJSON: []byte(c.Vertex.ServiceAccountKey),
		}); err != nil {
			return fmt.Errorf("vertex.serviceAccountKey: %w", err)
		}
	}
	return nil
}
