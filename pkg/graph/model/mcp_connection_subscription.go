package model

import (
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// McpConnectionSubscription is the GraphQL view of a subscription.
//
// It is written by hand rather than generated because it carries the connection
// id, which is not a field of the GraphQL type. A subscription's attached relays
// are keyed by connection and subscription together, and a field resolver is
// handed only this object.
type McpConnectionSubscription struct {
	ID           common.EntityID[configuration.McpConnectionSubscription] `json:"id"`
	ConnectionID common.EntityID[configuration.McpConnection]             `json:"-"`
	Name         string                                                   `json:"name"`
	Criteria     []*McpConnectionSubscriptionCriterion                    `json:"criteria"`
	TunnelKeys   []*McpConnectionTunnelKey                                `json:"tunnelKeys"`
	CreatedAt    time.Time                                                `json:"createdAt"`
	UpdatedAt    time.Time                                                `json:"updatedAt"`
}
