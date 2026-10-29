package model

import "fmt"

// ProviderType names a kind of model provider. The integer value is what the
// datastore holds, and it does not change. The key is what the remote store
// sends on the wire.
type ProviderType int

const (
	ProviderTypeAnthropic ProviderType = iota + 1
	ProviderTypeOpenAI
	ProviderTypeGoogleGenAI
	ProviderTypeOpenAICompatible
	ProviderTypeFireworks
	ProviderTypeCerebras
	ProviderTypeBedrock
)

// AllProviderTypes lists every type, in integer order.
var AllProviderTypes = []ProviderType{
	ProviderTypeAnthropic,
	ProviderTypeOpenAI,
	ProviderTypeGoogleGenAI,
	ProviderTypeOpenAICompatible,
	ProviderTypeFireworks,
	ProviderTypeCerebras,
	ProviderTypeBedrock,
}

var providerTypeKeys = map[ProviderType]string{
	ProviderTypeAnthropic:        "anthropic",
	ProviderTypeOpenAI:           "openai",
	ProviderTypeGoogleGenAI:      "googlegenai",
	ProviderTypeOpenAICompatible: "openai_compatible",
	ProviderTypeFireworks:        "fireworks",
	ProviderTypeCerebras:         "cerebras",
	ProviderTypeBedrock:          "bedrock",
}

// Key returns the wire string of the type. An unknown type returns an empty
// string.
func (t ProviderType) Key() string {
	return providerTypeKeys[t]
}

// String returns the key, or the integer for an unknown type.
func (t ProviderType) String() string {
	if key, ok := providerTypeKeys[t]; ok {
		return key
	}
	return fmt.Sprintf("ProviderType(%d)", int(t))
}

// ParseProviderType returns the type that a wire string names.
func ParseProviderType(key string) (ProviderType, error) {
	for providerType, candidate := range providerTypeKeys {
		if candidate == key {
			return providerType, nil
		}
	}
	return 0, fmt.Errorf("unknown model provider type %q", key)
}
