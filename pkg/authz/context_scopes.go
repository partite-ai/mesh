package authz

import (
	"context"
)

type scopesContextKeyType struct{}

var scopesContextKey scopesContextKeyType

func WithAllowedScopes(ctx context.Context, scopes ...Scope) context.Context {
	return context.WithValue(ctx, scopesContextKey, scopes)
}

func AllowedScopesFromContext(ctx context.Context) ([]Scope, bool) {
	scopes, ok := ctx.Value(scopesContextKey).([]Scope)
	return scopes, ok
}
