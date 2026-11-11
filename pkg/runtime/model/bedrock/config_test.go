package bedrock

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestValidate(t *testing.T) {
	keys := &StaticKeysConfig{AccessKeyID: "AKIAEXAMPLE"}
	cases := []struct {
		name    string
		config  ModelProviderConfig
		wantErr string
	}{
		{"API key", ModelProviderConfig{Region: "us-east-2"}, ""},
		{"static keys", ModelProviderConfig{Region: "us-east-2", StaticKeys: keys}, ""},
		{"region with three parts", ModelProviderConfig{Region: "us-gov-west-1"}, ""},
		{"region with a long area", ModelProviderConfig{Region: "ap-southeast-2"}, ""},
		{"empty region", ModelProviderConfig{}, "region is empty"},
		{"region with an underscore", ModelProviderConfig{Region: "us_east_2"}, `region "us_east_2" is not an AWS region name`},
		{"region in capitals", ModelProviderConfig{Region: "US-EAST-2"}, `region "US-EAST-2" is not an AWS region name`},
		{"region with no number", ModelProviderConfig{Region: "us-east"}, `region "us-east" is not an AWS region name`},
		{"static keys without an access key ID", ModelProviderConfig{Region: "us-east-2", StaticKeys: &StaticKeysConfig{}}, "staticKeys.accessKeyId is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.config.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
		})
	}
}

// A config without staticKeys reads an API key, and one with them reads the
// secret access key.
func TestTheConfigDecidesWhichSecretIsRead(t *testing.T) {
	both := provider.GivenSecrets{APIKeySecret: []byte("k"), SecretAccessKeySecret: []byte("secret")}
	got, err := readCredentials(context.Background(), apiKeyConfig(), both)
	if err != nil || got.apiKey != "k" || got.secretAccessKey != "" {
		t.Errorf("an API key config read %+v, %v; want only the API key", got, err)
	}
	got, err = readCredentials(context.Background(), staticKeysConfig(), both)
	if err != nil || got.apiKey != "" || got.accessKeyID != "AKIATEST" || got.secretAccessKey != "secret" {
		t.Errorf("a static keys config read %+v, %v; want only the access keys", got, err)
	}

	_, err = readCredentials(context.Background(), staticKeysConfig(), apiKeySecrets)
	if !errors.Is(err, credential.ErrNotFound) || !strings.Contains(err.Error(), "staticKeys.secretAccessKey is not set") {
		t.Errorf("a static keys config with only an API key stored got %v, want the secret access key not set", err)
	}
}
