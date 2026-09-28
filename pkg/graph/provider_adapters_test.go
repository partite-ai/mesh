package graph

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/99designs/gqlgen/graphql"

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
	cases := []struct {
		typ  rtmodel.ProviderType
		in   *model.ModelProviderConfigInput
		json string
		want model.ModelProviderConfig
	}{
		{rtmodel.ProviderTypeAnthropic, &model.ModelProviderConfigInput{Anthropic: graphql.OmittableOf(&model.ModelProviderConfigInputAnthropic{APIKey: "a"})}, `{"apiKey":"a"}`,
			&model.ModelProviderConfigAnthropic{APIKey: "a"}},
		{rtmodel.ProviderTypeOpenAI, &model.ModelProviderConfigInput{OpenAi: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAi{APIKey: "o"})}, `{"apiKey":"o"}`,
			&model.ModelProviderConfigOpenAi{APIKey: "o"}},
		{rtmodel.ProviderTypeOpenAICompatible, &model.ModelProviderConfigInput{OpenAICompatible: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAICompatible{URL: "http://x/v1"})}, `{"url":"http://x/v1","apiToken":null}`,
			&model.ModelProviderConfigOpenAICompatible{URL: "http://x/v1"}},
		{rtmodel.ProviderTypeGoogleGenAI, &model.ModelProviderConfigInput{GoogleGenAi: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAi{Gemini: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAIGeminiAPI{APIKey: "g"})})}, `{"gemini":{"apiKey":"g"}}`,
			&model.ModelProviderConfigGoogleGenAi{Gemini: &model.ModelProviderConfigGoogleGenAIGeminiAPI{APIKey: "g"}}},
		{rtmodel.ProviderTypeGoogleGenAI, &model.ModelProviderConfigInput{GoogleGenAi: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAi{Vertex: graphql.OmittableOf(&model.ModelProviderConfigInputGoogleGenAIVertex{ProjectID: "p", Location: "l", ServiceAccountKey: "k"})})}, `{"vertex":{"projectId":"p","location":"l","serviceAccountKey":"k"}}`,
			&model.ModelProviderConfigGoogleGenAi{Vertex: &model.ModelProviderConfigGoogleGenAIVertex{ProjectID: "p", Location: "l", ServiceAccountKey: "k"}}},
		{rtmodel.ProviderTypeFireworks, &model.ModelProviderConfigInput{Fireworks: graphql.OmittableOf(&model.ModelProviderConfigInputFireworks{APIKey: "f", AccountID: graphql.OmittableOf(ptr("acme"))})}, `{"apiKey":"f","accountId":"acme"}`,
			&model.ModelProviderConfigFireworks{APIKey: "f", AccountID: &acme}},
		{rtmodel.ProviderTypeCerebras, &model.ModelProviderConfigInput{Cerebras: graphql.OmittableOf(&model.ModelProviderConfigInputCerebras{APIKey: "c"})}, `{"apiKey":"c"}`,
			&model.ModelProviderConfigCerebras{APIKey: "c"}},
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
		got, err := a.providerConfigToGraphQL(json.RawMessage(raw))
		if err != nil {
			t.Fatalf("%s: %v", c.typ, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s: read back %#v want %#v", c.typ, got, c.want)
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
