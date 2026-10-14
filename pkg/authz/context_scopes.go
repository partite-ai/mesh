package authz

import (
	"context"
)

type callerContextKeyType struct{}

var callerContextKey callerContextKeyType

// authenticatedCaller is a caller that presented valid credentials.
type authenticatedCaller struct {
	scopes []Scope
}

// WithAllowedScopes records that the request's caller authenticated, and the
// scopes it holds, which may be none. Every way of authenticating calls it.
func WithAllowedScopes(ctx context.Context, scopes ...Scope) context.Context {
	return context.WithValue(ctx, callerContextKey, authenticatedCaller{scopes: scopes})
}

// AllowedScopesFromContext returns the scopes of the request's caller. It
// returns false when no caller authenticated.
func AllowedScopesFromContext(ctx context.Context) ([]Scope, bool) {
	caller, ok := ctx.Value(callerContextKey).(authenticatedCaller)
	return caller.scopes, ok
}
