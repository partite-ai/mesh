package all_test

import (
	"reflect"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/all"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func TestEveryProviderTypeIsRegistered(t *testing.T) {
	if got := provider.Types(); !reflect.DeepEqual(got, model.AllProviderTypes) {
		t.Fatalf("got %v want %v", got, model.AllProviderTypes)
	}
}

func TestEveryProviderDeclaresASecretField(t *testing.T) {
	for _, providerType := range provider.Types() {
		secrets, err := provider.SecretFields(providerType)
		if err != nil || len(secrets) == 0 {
			t.Fatalf("%s: %v %v", providerType, secrets, err)
		}
	}
}

func TestOnlyOpenAIGoogleAndBedrockEmbed(t *testing.T) {
	want := map[model.ProviderType]bool{model.ProviderTypeOpenAI: true, model.ProviderTypeGoogleGenAI: true, model.ProviderTypeBedrock: true}
	for _, providerType := range provider.Types() {
		if provider.SupportsEmbeddings(providerType) != want[providerType] {
			t.Fatalf("%s embeds=%v", providerType, provider.SupportsEmbeddings(providerType))
		}
	}
}
