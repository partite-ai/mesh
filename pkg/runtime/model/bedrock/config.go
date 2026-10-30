package bedrock

import (
	"errors"
	"fmt"
	"regexp"
)

// BearerTokenEnv names the environment variable that holds an Amazon Bedrock
// API key.
const BearerTokenEnv = "AWS_BEARER_TOKEN_BEDROCK"

var regionPattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d+$`)

type ModelProviderConfig struct {
	Region     string            `json:"region"`
	APIKey     string            `json:"apiKey,omitempty"`
	StaticKeys *StaticKeysConfig `json:"staticKeys,omitempty"`
}

type StaticKeysConfig struct {
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
}

// Validate requires a region name and exactly one credential: an API key or
// a pair of access keys.
func (c *ModelProviderConfig) Validate() error {
	if c.Region == "" {
		return errors.New("region is empty")
	}
	if !regionPattern.MatchString(c.Region) {
		return fmt.Errorf("region %q is not an AWS region name", c.Region)
	}
	switch {
	case c.APIKey == "" && c.StaticKeys == nil:
		return errors.New("set apiKey or staticKeys")
	case c.APIKey != "" && c.StaticKeys != nil:
		return errors.New("apiKey and staticKeys cannot both be set")
	case c.StaticKeys != nil:
		if c.StaticKeys.AccessKeyID == "" {
			return errors.New("staticKeys.accessKeyId is empty")
		}
		if c.StaticKeys.SecretAccessKey == "" {
			return errors.New("staticKeys.secretAccessKey is empty")
		}
	}
	return nil
}
