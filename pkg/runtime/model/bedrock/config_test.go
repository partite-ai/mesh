package bedrock

import "testing"

func TestValidate(t *testing.T) {
	keys := &StaticKeysConfig{AccessKeyID: "AKIAEXAMPLE", SecretAccessKey: "s"}
	cases := []struct {
		name    string
		config  ModelProviderConfig
		wantErr string
	}{
		{"API key", ModelProviderConfig{Region: "us-east-2", APIKey: "k"}, ""},
		{"static keys", ModelProviderConfig{Region: "us-east-2", StaticKeys: keys}, ""},
		{"region with three parts", ModelProviderConfig{Region: "us-gov-west-1", APIKey: "k"}, ""},
		{"region with a long area", ModelProviderConfig{Region: "ap-southeast-2", APIKey: "k"}, ""},
		{"no credential", ModelProviderConfig{Region: "us-east-2"}, "set apiKey or staticKeys"},
		{"both credentials", ModelProviderConfig{Region: "us-east-2", APIKey: "k", StaticKeys: keys}, "apiKey and staticKeys cannot both be set"},
		{"empty region", ModelProviderConfig{APIKey: "k"}, "region is empty"},
		{"region with an underscore", ModelProviderConfig{Region: "us_east_2", APIKey: "k"}, `region "us_east_2" is not an AWS region name`},
		{"region in capitals", ModelProviderConfig{Region: "US-EAST-2", APIKey: "k"}, `region "US-EAST-2" is not an AWS region name`},
		{"region with no number", ModelProviderConfig{Region: "us-east", APIKey: "k"}, `region "us-east" is not an AWS region name`},
		{"static keys without an access key ID", ModelProviderConfig{Region: "us-east-2", StaticKeys: &StaticKeysConfig{SecretAccessKey: "s"}}, "staticKeys.accessKeyId is empty"},
		{"static keys without a secret access key", ModelProviderConfig{Region: "us-east-2", StaticKeys: &StaticKeysConfig{AccessKeyID: "AKIAEXAMPLE"}}, "staticKeys.secretAccessKey is empty"},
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
