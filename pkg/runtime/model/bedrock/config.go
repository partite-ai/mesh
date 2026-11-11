package bedrock

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// APIKeySecret is the role of the API key in the provider's secrets.
// SecretAccessKeySecret is the role of the secret access key, when the
// provider uses access keys.
const (
	APIKeySecret          credential.SecretRole = "apiKey"
	SecretAccessKeySecret credential.SecretRole = "staticKeys.secretAccessKey"
)

var regionPattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d+$`)

// ModelProviderConfig is what a Bedrock provider holds besides its secrets: its
// region, and the access key ID when it uses access keys. With no StaticKeys,
// it uses an API key.
type ModelProviderConfig struct {
	Region     string            `json:"region"`
	StaticKeys *StaticKeysConfig `json:"staticKeys,omitempty"`
}

type StaticKeysConfig struct {
	AccessKeyID string `json:"accessKeyId"`
}

// Validate requires a region name, and an access key ID with access keys.
func (c *ModelProviderConfig) Validate() error {
	if c.Region == "" {
		return errors.New("region is empty")
	}
	if !regionPattern.MatchString(c.Region) {
		return fmt.Errorf("region %q is not an AWS region name", c.Region)
	}
	if c.StaticKeys != nil && c.StaticKeys.AccessKeyID == "" {
		return errors.New("staticKeys.accessKeyId is empty")
	}
	return nil
}

// awsCredentials is what a provider signs its requests with in its region:
// an API key, or a pair of access keys.
type awsCredentials struct {
	region          string
	apiKey          string
	accessKeyID     string
	secretAccessKey string
}

// readCredentials reads the secret the config uses.
func readCredentials(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets) (*awsCredentials, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if c.StaticKeys == nil {
		apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
		if err != nil {
			return nil, err
		}
		return &awsCredentials{region: c.Region, apiKey: apiKey}, nil
	}
	secretAccessKey, err := provider.ReadSecret(ctx, secrets, SecretAccessKeySecret)
	if err != nil {
		return nil, err
	}
	return &awsCredentials{region: c.Region, accessKeyID: c.StaticKeys.AccessKeyID, secretAccessKey: secretAccessKey}, nil
}
