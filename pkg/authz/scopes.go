package authz

import (
	"fmt"
	"slices"
	"strings"
)

type Scope string

const (
	ScopeConfigurationRead  Scope = "configuration:read"
	ScopeConfigurationWrite Scope = "configuration:write"
	ScopeMeshConverse       Scope = "mesh:converse"
	ScopeMeshTrace          Scope = "mesh:trace"
	// ScopeCredentialsUse lets a mesh configured from the cloud read the
	// credentials it runs with and get their access tokens.
	ScopeCredentialsUse Scope = "credentials:use"
)

// mcp-connection:connect was removed. It granted nothing in particular, because
// CheckScope discards the resource id it is given, so any key holding it could
// attach to every MCP connection. Relays now authenticate with a tunnel key that
// names exactly one subscription, which leaves no parameter to validate.

// KnownScopes is every scope the system defines, in the order they are worth
// showing to someone who got one wrong.
var KnownScopes = []Scope{
	ScopeConfigurationRead,
	ScopeConfigurationWrite,
	ScopeMeshConverse,
	ScopeMeshTrace,
	ScopeCredentialsUse,
}

// ParseScopes turns the strings a caller supplied into scopes.
//
// An unrecognised scope is an error rather than a string that is stored and never
// matches. A key holding one looks configured and authorises nothing, which is the
// kind of mistake that surfaces as a puzzling 401 long after it was made — a typo,
// or a scope that has since been removed.
//
// Surrounding whitespace is tolerated, since a scope is often pasted. Nothing else
// is: the point is to catch what would otherwise be silently useless.
func ParseScopes(in []string) ([]Scope, error) {
	scopes := make([]Scope, 0, len(in))
	var unknown []string

	for _, raw := range in {
		scope := Scope(strings.TrimSpace(raw))
		if !slices.Contains(KnownScopes, scope) {
			unknown = append(unknown, raw)
			continue
		}
		scopes = append(scopes, scope)
	}

	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown %s: %s. The scopes are %s",
			plural(len(unknown), "scope", "scopes"),
			quotedList(unknown),
			scopeList(KnownScopes))
	}
	return scopes, nil
}

// ScopeStrings renders scopes for storage.
func ScopeStrings(scopes []Scope) []string {
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		out = append(out, string(scope))
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func quotedList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, fmt.Sprintf("%q", v))
	}
	return strings.Join(quoted, ", ")
}

func scopeList(scopes []Scope) string {
	return strings.Join(ScopeStrings(scopes), ", ")
}
