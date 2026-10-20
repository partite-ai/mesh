package runtime

import (
	"context"
	"database/sql"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
)

// Owner is the caller that created a conversation through an access point.
type Owner struct {
	AccessPointID string
	Issuer        string
	Subject       string
}

type ownerKey struct{}

// WithOwner limits the conversations a store reaches through ctx to those the
// owner created, and records the owner on a conversation created through ctx.
// A conversation of anyone else is not found, so its existence does not show.
func WithOwner(ctx context.Context, owner Owner) context.Context {
	return context.WithValue(ctx, ownerKey{}, owner)
}

// OwnerFromContext returns the owner WithOwner set on ctx, if any.
func OwnerFromContext(ctx context.Context) (Owner, bool) {
	owner, ok := ctx.Value(ownerKey{}).(Owner)
	return owner, ok
}

// checkOwner reports sql.ErrNoRows for a conversation the owner in ctx, if
// any, did not create.
func checkOwner(ctx context.Context, c *convdb.Conversation) error {
	owner, ok := OwnerFromContext(ctx)
	if !ok {
		return nil
	}
	if !c.OwnerAccessPointID.HasValue() ||
		c.OwnerAccessPointID.Value() != owner.AccessPointID ||
		c.OwnerIssuer.Value() != owner.Issuer ||
		c.OwnerSubject.Value() != owner.Subject {
		return sql.ErrNoRows
	}
	return nil
}
