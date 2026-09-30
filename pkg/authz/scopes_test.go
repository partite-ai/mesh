package authz

import (
	"strings"
	"testing"
)

func TestParseScopesAcceptsEveryKnownScope(t *testing.T) {
	in := ScopeStrings(KnownScopes)

	got, err := ParseScopes(in)
	if err != nil {
		t.Fatalf("ParseScopes: %v", err)
	}
	if len(got) != len(KnownScopes) {
		t.Fatalf("got %d scopes, want %d", len(got), len(KnownScopes))
	}
	for i, scope := range got {
		if scope != KnownScopes[i] {
			t.Fatalf("scope %d = %q, want %q", i, scope, KnownScopes[i])
		}
	}
}

// A key with no scopes authorises nothing, which is a legitimate thing to ask for.
func TestParseScopesAcceptsNone(t *testing.T) {
	for _, in := range [][]string{nil, {}} {
		got, err := ParseScopes(in)
		if err != nil {
			t.Fatalf("ParseScopes(%v): %v", in, err)
		}
		if len(got) != 0 {
			t.Fatalf("got %d scopes, want none", len(got))
		}
	}
}

// The scope that was removed is the case this exists for: a client still sending it
// would otherwise get a key that looks configured and authorises nothing.
func TestParseScopesRejectsARemovedScope(t *testing.T) {
	_, err := ParseScopes([]string{"configuration:read", "mcp-connection:connect"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "mcp-connection:connect") {
		t.Fatalf("expected the error to quote the scope, got %v", err)
	}
	// And say what the alternatives are, since the caller has to pick one.
	if !strings.Contains(err.Error(), "configuration:write") {
		t.Fatalf("expected the error to list the known scopes, got %v", err)
	}
}

func TestParseScopesRejectsATypo(t *testing.T) {
	if _, err := ParseScopes([]string{"configuraton:read"}); err == nil {
		t.Fatal("expected a misspelled scope to be refused")
	}
}

// Case matters. Accepting a different case would mean storing something the checker
// never matches, which is the failure this is meant to prevent.
func TestParseScopesIsCaseSensitive(t *testing.T) {
	if _, err := ParseScopes([]string{"Configuration:Read"}); err == nil {
		t.Fatal("expected a differently cased scope to be refused")
	}
}

// A scope is often pasted, so surrounding whitespace is tolerated and normalised
// away rather than being stored and never matching.
func TestParseScopesTrimsWhitespace(t *testing.T) {
	got, err := ParseScopes([]string{"  configuration:read\n"})
	if err != nil {
		t.Fatalf("ParseScopes: %v", err)
	}
	if len(got) != 1 || got[0] != ScopeConfigurationRead {
		t.Fatalf("got %v", got)
	}
}

// Every unknown scope is named, not just the first, so one round trip fixes them
// all.
func TestParseScopesNamesEveryUnknownScope(t *testing.T) {
	_, err := ParseScopes([]string{"nope", "configuration:read", "also-nope"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "nope") || !strings.Contains(err.Error(), "also-nope") {
		t.Fatalf("expected both unknown scopes in the error, got %v", err)
	}
	if !strings.Contains(err.Error(), "unknown scopes") {
		t.Fatalf("expected the plural, got %v", err)
	}
}

func TestParseScopesUsesTheSingularForOne(t *testing.T) {
	_, err := ParseScopes([]string{"nope"})
	if err == nil || !strings.Contains(err.Error(), "unknown scope:") {
		t.Fatalf("expected the singular, got %v", err)
	}
}

// The checker matches on the exact string, so anything ParseScopes accepts has to
// be something CheckScope can match.
func TestEveryKnownScopeIsCheckable(t *testing.T) {
	ctx := WithAllowedScopes(t.Context(), KnownScopes...)
	checker := ContextScopeChecker{}

	for _, scope := range KnownScopes {
		if !checker.CheckScope(ctx, scope, "") {
			t.Fatalf("scope %q is defined but does not check", scope)
		}
	}
}
