package authz

import (
	"context"
	"slices"
)

type ScopeChecker interface {
	// CheckScope checks if the provided scope is allowed for the current user.
	CheckScope(ctx context.Context, scope Scope, resourceID string) bool
}

type AllowAllScopeChecker struct{}

func (a *AllowAllScopeChecker) CheckScope(ctx context.Context, scope Scope, resourceID string) bool {
	return true
}

type ContextScopeChecker struct{}

func (a ContextScopeChecker) CheckScope(ctx context.Context, scope Scope, resourceID string) bool {
	scopes, ok := AllowedScopesFromContext(ctx)
	if !ok {
		return false
	}

	return slices.Contains(scopes, scope)
}
