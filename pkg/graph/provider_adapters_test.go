package graph

import (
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

// An adapterCase is an input of one provider type, with the config it
// stores and the secrets it stores apart.
type adapterCase struct {
	typ     rtmodel.ProviderType
	in      *model.ModelProviderConfigInput
	json    string
	secrets provider.GivenSecrets
	want    model.ModelProviderConfig
}

// adapterCases cover every provider type.
var adapterCases = func() []adapterCase {
	acme := "acme"
	tok := "t"
	return []adapterCase{
		{rtmodel.ProviderTypeAnthropic, &model.ModelProviderConfigInput{Anthropic: graphql.OmittableOf(&model.ModelProviderConfigInputAnthropic{APIKey: "a"})}, `{}`,
			provider.GivenSecrets{"apiKey": []byte("a")},
			&model.ModelProviderConfigAnthropic{APIKeySet: true}},
		{rtmodel.ProviderTypeOpenAI, &model.ModelProviderConfigInput{OpenAi: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAi{APIKey: "o"})}, `{}`,
			provider.GivenSecrets{"apiKey": []byte("o")},
			&model.ModelProviderConfigOpenAi{APIKeySet: true}},
		{rtmodel.ProviderTypeOpenAICompatible, &model.ModelProviderConfigInput{OpenAICompatible: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAICompatible{URL: "http://x/v1"})}, `{"url":"http://x/v1"}`,
			provider.GivenSecrets{},
			&model.ModelProviderConfigOpenAICompatible{URL: "http://x/v1", APITokenSet: false}},
		{rtmodel.ProviderTypeOpenAICompatible, &model.ModelProviderConfigInput{OpenAICompatible: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAICompatible{URL: "http://x/v1", APIToken: graphql.OmittableOf(&tok)})}, `{"url":"http://x/v1"}`,
			provider.GivenSecrets{"apiToken": []byte("t")},
			&model.ModelProviderConfigOpenAICompatible{URL: "http://x/v1", APITokenSet: true}},
		{rtmodel.ProviderTypeGoogleGenAI, &model.ModelProviderConfigInput{GoogleGenAi: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAi{Gemini: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAIGeminiAPI{APIKey: "g"})})}, `{"gemini":{}}`,
			provider.GivenSecrets{"gemini.apiKey": []byte("g")},
			&model.ModelProviderConfigGoogleGenAi{Gemini: &model.ModelProviderConfigGoogleGenAIGeminiAPI{APIKeySet: true}}},
		{rtmodel.ProviderTypeFireworks, &model.ModelProviderConfigInput{Fireworks: graphql.OmittableOf(&model.ModelProviderConfigInputFireworks{APIKey: "f", AccountID: graphql.OmittableOf(ptr("acme"))})}, `{"accountId":"acme"}`,
			provider.GivenSecrets{"apiKey": []byte("f")},
			&model.ModelProviderConfigFireworks{APIKeySet: true, AccountID: &acme}},
		{rtmodel.ProviderTypeCerebras, &model.ModelProviderConfigInput{Cerebras: graphql.OmittableOf(&model.ModelProviderConfigInputCerebras{APIKey: "c"})}, `{}`,
			provider.GivenSecrets{"apiKey": []byte("c")},
			&model.ModelProviderConfigCerebras{APIKeySet: true}},
		{rtmodel.ProviderTypeBedrock, &model.ModelProviderConfigInput{Bedrock: graphql.OmittableOf(&model.ModelProviderConfigInputBedrock{Region: "us-east-2", APIKey: graphql.OmittableOf(&model.ModelProviderConfigInputBedrockAPIKey{APIKey: "k"})})}, `{"region":"us-east-2"}`,
			provider.GivenSecrets{"apiKey": []byte("k")},
			&model.ModelProviderConfigBedrock{Region: "us-east-2", APIKey: &model.ModelProviderConfigBedrockAPIKey{APIKeySet: true}}},
		{rtmodel.ProviderTypeBedrock, &model.ModelProviderConfigInput{Bedrock: graphql.OmittableOf(&model.ModelProviderConfigInputBedrock{Region: "us-east-2", StaticKeys: graphql.OmittableOf(&model.ModelProviderConfigInputBedrockStaticKeys{AccessKeyID: "AKIA", SecretAccessKey: "s"})})}, `{"region":"us-east-2","staticKeys":{"accessKeyId":"AKIA"}}`,
			provider.GivenSecrets{"staticKeys.secretAccessKey": []byte("s")},
			&model.ModelProviderConfigBedrock{Region: "us-east-2", StaticKeys: &model.ModelProviderConfigBedrockStaticKeys{AccessKeyID: "AKIA", SecretAccessKeySet: true}}},
	}
}()

// The roles are the ones stored before, so the secrets already stored are
// still read.
func TestEachAdapterRoundTripsItsConfig(t *testing.T) {
	for _, c := range adapterCases {
		a, err := adapterFor(c.typ)
		if err != nil {
			t.Fatal(err)
		}
		raw, secrets, err := a.providerConfigFromInput(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.typ, err)
		}
		if string(raw) != c.json {
			t.Fatalf("%s: stored %s want %s", c.typ, raw, c.json)
		}
		if !reflect.DeepEqual(secrets, c.secrets) {
			t.Fatalf("%s: secrets %q want %q", c.typ, secrets, c.secrets)
		}
		got, err := a.providerConfigToGraphQL(raw, func(role credential.SecretRole) bool {
			_, ok := secrets[role]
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

func TestAnAdapterRefusesAnEmptyKey(t *testing.T) {
	a, _ := adapterFor(rtmodel.ProviderTypeAnthropic)
	_, _, err := a.providerConfigFromInput(&model.ModelProviderConfigInput{Anthropic: graphql.OmittableOf(&model.ModelProviderConfigInputAnthropic{})})
	if err == nil || err.Error() != "apiKey is empty" {
		t.Fatalf("got %v, want apiKey is empty", err)
	}
}

// The token is optional, so an empty one is no token.
func TestAnEmptyOptionalTokenIsNotStored(t *testing.T) {
	a, _ := adapterFor(rtmodel.ProviderTypeOpenAICompatible)
	empty := ""
	_, secrets, err := a.providerConfigFromInput(&model.ModelProviderConfigInput{OpenAICompatible: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAICompatible{URL: "http://x/v1", APIToken: graphql.OmittableOf(&empty)})})
	if err != nil || len(secrets) != 0 {
		t.Fatalf("got secrets %q, %v; want none", secrets, err)
	}
}

func TestABedrockInputNeedsExactlyOneCredential(t *testing.T) {
	a, _ := adapterFor(rtmodel.ProviderTypeBedrock)
	apiKey := graphql.OmittableOf(&model.ModelProviderConfigInputBedrockAPIKey{APIKey: "k"})
	staticKeys := graphql.OmittableOf(&model.ModelProviderConfigInputBedrockStaticKeys{AccessKeyID: "AKIA", SecretAccessKey: "s"})
	for want, in := range map[string]*model.ModelProviderConfigInputBedrock{
		"set apiKey or staticKeys":                 {Region: "us-east-2"},
		"apiKey and staticKeys cannot both be set": {Region: "us-east-2", APIKey: apiKey, StaticKeys: staticKeys},
	} {
		_, _, err := a.providerConfigFromInput(&model.ModelProviderConfigInput{Bedrock: graphql.OmittableOf(in)})
		if err == nil || err.Error() != want {
			t.Errorf("got %v, want %q", err, want)
		}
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

// A secret's role is the dotted path of its input field, for example
// "gemini.apiKey". The test reads the gqlgen schema, so it checks the fields
// that a client can select, for every secret the adapter cases store.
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
		if !slices.ContainsFunc(adapterCases, func(c adapterCase) bool {
			return c.typ == providerType
		}) {
			t.Fatalf("%s has no adapter case", providerType)
		}
	}
	for _, c := range adapterCases {
		name := configTypeNames[c.typ]
		for role := range c.secrets {
			typ := schema.Types[name]
			segments := strings.Split(string(role), ".")
			for _, segment := range segments[:len(segments)-1] {
				field := typ.Fields.ForName(segment)
				if field == nil {
					t.Fatalf("%s: %s has no field %s on the way to %s", c.typ, typ.Name, segment, role)
				}
				typ = schema.Types[field.Type.Name()]
			}
			last := segments[len(segments)-1]
			// An object field of that name holds only "...Set" flags, as the
			// Bedrock apiKey member does. A scalar field would hold the secret.
			if field := typ.Fields.ForName(last); field != nil && schema.Types[field.Type.Name()].Kind != ast.Object {
				t.Errorf("%s: %s.%s exposes the secret %s", c.typ, typ.Name, last, role)
			}
		}
	}
}

func TestAnAdapterRefusesAnAbsentMember(t *testing.T) {
	a, _ := adapterFor(rtmodel.ProviderTypeCerebras)
	if _, _, err := a.providerConfigFromInput(&model.ModelProviderConfigInput{}); err == nil {
		t.Fatal("expected an error")
	}
}

func ptr[T any](v T) *T { return &v }
