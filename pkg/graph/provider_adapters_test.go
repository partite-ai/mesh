package graph

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/graph/generated"
	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/all"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestEveryRegisteredTypeHasAnAdapter(t *testing.T) {
	for _, providerType := range provider.Types() {
		if _, err := adapterFor(providerType); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEveryGraphQLTypeHasAnAdapter(t *testing.T) {
	for _, graphQLType := range model.AllModelProviderType {
		a, err := adapterForGraphQL(graphQLType)
		if err != nil {
			t.Fatal(err)
		}
		if a.graphQLType() != graphQLType {
			t.Fatalf("%s maps to %s", graphQLType, a.graphQLType())
		}
	}
}

func TestMembersAreCounted(t *testing.T) {
	in := &model.ModelProviderConfigInput{}
	if setProviderConfigMembers(nil) != 0 {
		t.Fatal("nil input should count as no members")
	}
	if setProviderConfigMembers(in) != 0 {
		t.Fatal("empty input counted")
	}
	in.Anthropic = graphql.OmittableOf(&model.ModelProviderConfigInputAnthropic{APIKey: "k"})
	in.Cerebras = graphql.OmittableOf(&model.ModelProviderConfigInputCerebras{APIKey: "k"})
	if setProviderConfigMembers(in) != 2 {
		t.Fatal("two members not counted")
	}
}

func TestEachAdapterRoundTripsItsConfig(t *testing.T) {
	acme := "acme"
	tok := "t"
	cases := []struct {
		typ  rtmodel.ProviderType
		in   *model.ModelProviderConfigInput
		json string
		want model.ModelProviderConfig
	}{
		{rtmodel.ProviderTypeAnthropic, &model.ModelProviderConfigInput{Anthropic: graphql.OmittableOf(&model.ModelProviderConfigInputAnthropic{APIKey: "a"})}, `{"apiKey":"a"}`,
			&model.ModelProviderConfigAnthropic{APIKeySet: true}},
		{rtmodel.ProviderTypeOpenAI, &model.ModelProviderConfigInput{OpenAi: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAi{APIKey: "o"})}, `{"apiKey":"o"}`,
			&model.ModelProviderConfigOpenAi{APIKeySet: true}},
		{rtmodel.ProviderTypeOpenAICompatible, &model.ModelProviderConfigInput{OpenAICompatible: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAICompatible{URL: "http://x/v1"})}, `{"url":"http://x/v1","apiToken":null}`,
			&model.ModelProviderConfigOpenAICompatible{URL: "http://x/v1", APITokenSet: false}},
		{rtmodel.ProviderTypeOpenAICompatible, &model.ModelProviderConfigInput{OpenAICompatible: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAICompatible{URL: "http://x/v1", APIToken: graphql.OmittableOf(&tok)})}, `{"url":"http://x/v1","apiToken":"t"}`,
			&model.ModelProviderConfigOpenAICompatible{URL: "http://x/v1", APITokenSet: true}},
		{rtmodel.ProviderTypeGoogleGenAI, &model.ModelProviderConfigInput{GoogleGenAi: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAi{Gemini: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAIGeminiAPI{APIKey: "g"})})}, `{"gemini":{"apiKey":"g"}}`,
			&model.ModelProviderConfigGoogleGenAi{Gemini: &model.ModelProviderConfigGoogleGenAIGeminiAPI{APIKeySet: true}}},
		{rtmodel.ProviderTypeGoogleGenAI, &model.ModelProviderConfigInput{GoogleGenAi: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAi{Vertex: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAIVertex{ProjectID: "p", Location: "l", ServiceAccountKey: "k"})})}, `{"vertex":{"projectId":"p","location":"l","serviceAccountKey":"k"}}`,
			&model.ModelProviderConfigGoogleGenAi{Vertex: &model.ModelProviderConfigGoogleGenAIVertex{ProjectID: "p", Location: "l", ServiceAccountKeySet: true}}},
		{rtmodel.ProviderTypeFireworks, &model.ModelProviderConfigInput{Fireworks: graphql.OmittableOf(&model.ModelProviderConfigInputFireworks{APIKey: "f", AccountID: graphql.OmittableOf(ptr("acme"))})}, `{"apiKey":"f","accountId":"acme"}`,
			&model.ModelProviderConfigFireworks{APIKeySet: true, AccountID: &acme}},
		{rtmodel.ProviderTypeCerebras, &model.ModelProviderConfigInput{Cerebras: graphql.OmittableOf(&model.ModelProviderConfigInputCerebras{APIKey: "c"})}, `{"apiKey":"c"}`,
			&model.ModelProviderConfigCerebras{APIKeySet: true}},
		{rtmodel.ProviderTypeBedrock, &model.ModelProviderConfigInput{Bedrock: graphql.OmittableOf(&model.ModelProviderConfigInputBedrock{Region: "us-east-2", APIKey: graphql.OmittableOf(&model.ModelProviderConfigInputBedrockAPIKey{APIKey: "k"})})}, `{"region":"us-east-2","apiKey":"k"}`,
			&model.ModelProviderConfigBedrock{Region: "us-east-2", APIKey: &model.ModelProviderConfigBedrockAPIKey{APIKeySet: true}}},
		{rtmodel.ProviderTypeBedrock, &model.ModelProviderConfigInput{Bedrock: graphql.OmittableOf(&model.ModelProviderConfigInputBedrock{Region: "us-east-2", StaticKeys: graphql.OmittableOf(&model.ModelProviderConfigInputBedrockStaticKeys{AccessKeyID: "AKIA", SecretAccessKey: "s"})})}, `{"region":"us-east-2","staticKeys":{"accessKeyId":"AKIA","secretAccessKey":"s"}}`,
			&model.ModelProviderConfigBedrock{Region: "us-east-2", StaticKeys: &model.ModelProviderConfigBedrockStaticKeys{AccessKeyID: "AKIA", SecretAccessKeySet: true}}},
	}
	for _, c := range cases {
		a, err := adapterFor(c.typ)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := a.providerConfigFromInput(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.typ, err)
		}
		if string(raw) != c.json {
			t.Fatalf("%s: got %s want %s", c.typ, raw, c.json)
		}
		// What is stored: the config without its secrets, which are kept apart.
		fields, err := provider.SecretFields(c.typ)
		if err != nil {
			t.Fatal(err)
		}
		public, secrets, err := provider.SplitSecrets(raw, fields)
		if err != nil {
			t.Fatal(err)
		}
		got, err := a.providerConfigToGraphQL(public, func(field string) bool {
			_, ok := secrets[credential.SecretRole(field)]
			return ok
		})
		if err != nil {
			t.Fatalf("%s: %v", c.typ, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s: read back %#v want %#v", c.typ, got, c.want)
		}
	}
}

// An empty key is not kept as a secret.
func TestAnEmptySecretIsNotStored(t *testing.T) {
	public, secrets, err := provider.SplitSecrets(json.RawMessage(`{"apiKey":""}`), []string{"apiKey"})
	if err != nil {
		t.Fatal(err)
	}
	if len(secrets) != 0 || string(public) != `{}` {
		t.Fatalf("stored %s with secrets %v", public, secrets)
	}
}

func TestBedrockSecretsAreSplitFromTheConfig(t *testing.T) {
	fields, err := provider.SecretFields(rtmodel.ProviderTypeBedrock)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"apiKey", "staticKeys.secretAccessKey"}; !slices.Equal(fields, want) {
		t.Fatalf("secret fields = %v, want %v", fields, want)
	}
	raw := json.RawMessage(`{"region":"us-east-2","apiKey":"k","staticKeys":{"accessKeyId":"AKIA","secretAccessKey":"s"}}`)
	public, secrets, err := provider.SplitSecrets(raw, fields)
	if err != nil {
		t.Fatal(err)
	}
	if string(public) != `{"region":"us-east-2","staticKeys":{"accessKeyId":"AKIA"}}` {
		t.Fatalf("stored %s", public)
	}
	if len(secrets) != 2 {
		t.Fatalf("kept %d secrets, want 2", len(secrets))
	}
}

// configTypeNames maps each provider type to its member of the
// ModelProviderConfig union. A new provider type must be added here, or the
// test below fails, so no provider's secret can reach the API unchecked.
var configTypeNames = map[rtmodel.ProviderType]string{
	rtmodel.ProviderTypeAnthropic:        "ModelProviderConfigAnthropic",
	rtmodel.ProviderTypeOpenAI:           "ModelProviderConfigOpenAI",
	rtmodel.ProviderTypeGoogleGenAI:      "ModelProviderConfigGoogleGenAI",
	rtmodel.ProviderTypeOpenAICompatible: "ModelProviderConfigOpenAICompatible",
	rtmodel.ProviderTypeFireworks:        "ModelProviderConfigFireworks",
	rtmodel.ProviderTypeCerebras:         "ModelProviderConfigCerebras",
	rtmodel.ProviderTypeBedrock:          "ModelProviderConfigBedrock",
}

// A SecretFields path is dotted, for example "gemini.apiKey". The test reads
// the gqlgen schema, so it checks the fields that a client can select.
func TestNoSecretFieldReachesTheOutputTypes(t *testing.T) {
	schema := generated.NewExecutableSchema(generated.Config{}).Schema()
	union := schema.Types["ModelProviderConfig"]
	if union == nil {
		t.Fatal("no ModelProviderConfig union")
	}
	if len(union.Types) != len(configTypeNames) {
		t.Fatalf("the union has %d members, configTypeNames %d", len(union.Types), len(configTypeNames))
	}
	for _, providerType := range provider.Types() {
		name, ok := configTypeNames[providerType]
		if !ok {
			t.Fatalf("%s has no entry in configTypeNames", providerType)
		}
		if !slices.Contains(union.Types, name) {
			t.Fatalf("%s is not a member of ModelProviderConfig", name)
		}
		secrets, err := provider.SecretFields(providerType)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range secrets {
			typ := schema.Types[name]
			segments := strings.Split(path, ".")
			for _, segment := range segments[:len(segments)-1] {
				field := typ.Fields.ForName(segment)
				if field == nil {
					t.Fatalf("%s: %s has no field %s on the way to %s", providerType, typ.Name, segment, path)
				}
				typ = schema.Types[field.Type.Name()]
			}
			last := segments[len(segments)-1]
			// An object field of that name holds only "...Set" flags, as the
			// Bedrock apiKey member does. A scalar field would hold the secret.
			if field := typ.Fields.ForName(last); field != nil && schema.Types[field.Type.Name()].Kind != ast.Object {
				t.Errorf("%s: %s.%s exposes the secret %s", providerType, typ.Name, last, path)
			}
		}
	}
}

func TestAnAdapterRefusesAnAbsentMember(t *testing.T) {
	a, _ := adapterFor(rtmodel.ProviderTypeCerebras)
	if _, err := a.providerConfigFromInput(&model.ModelProviderConfigInput{}); err == nil {
		t.Fatal("expected an error")
	}
}

func ptr[T any](v T) *T { return &v }
