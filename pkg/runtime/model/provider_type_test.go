package model

import "testing"

func TestEveryProviderTypeRoundTripsThroughItsKey(t *testing.T) {
	for _, providerType := range AllProviderTypes {
		parsed, err := ParseProviderType(providerType.Key())
		if err != nil {
			t.Fatalf("%v: %v", providerType, err)
		}
		if parsed != providerType {
			t.Fatalf("%v parsed as %v", providerType, parsed)
		}
	}
}

func TestTheWireKeysAreTheOnesTheRemoteStoreSendsToday(t *testing.T) {
	want := map[ProviderType]string{
		ProviderTypeAnthropic:        "anthropic",
		ProviderTypeOpenAI:           "openai",
		ProviderTypeGoogleGenAI:      "googlegenai",
		ProviderTypeOpenAICompatible: "openai_compatible",
		ProviderTypeFireworks:        "fireworks",
		ProviderTypeCerebras:         "cerebras",
	}
	for providerType, key := range want {
		if providerType.Key() != key {
			t.Fatalf("%d: got %q want %q", int(providerType), providerType.Key(), key)
		}
	}
}

func TestTheIntegerValuesAreTheStoredOnes(t *testing.T) {
	if ProviderTypeAnthropic != 1 || ProviderTypeOpenAI != 2 || ProviderTypeGoogleGenAI != 3 ||
		ProviderTypeOpenAICompatible != 4 || ProviderTypeFireworks != 5 || ProviderTypeCerebras != 6 {
		t.Fatal("provider type integer values changed")
	}
}

func TestAnUnknownKeyDoesNotParse(t *testing.T) {
	if _, err := ParseProviderType("no-such-provider"); err == nil {
		t.Fatal("expected an error")
	}
}
