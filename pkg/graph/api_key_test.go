package graph

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// A key's display key is its bearer token with the secret left out.
func TestAnAPIKeyIsDisplayedWithoutItsSecret(t *testing.T) {
	got, err := (&apiKeyResolver{&Resolver{}}).DisplayKey(context.Background(), &configuration.ApiKey{Kid: "abc123"})
	if err != nil || got != "prt_ak_abc123_…" {
		t.Errorf("display key = %q, %v; want prt_ak_abc123_…", got, err)
	}
}
