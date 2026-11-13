package graph

import (
	"context"
	"fmt"

	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/optional"
)

// subscriptionsForConnection reads a connection's subscriptions with their
// credentials, for the GraphQL representation.
func (r *Resolver) subscriptionsForConnection(ctx context.Context, connectionID configuration.McpConnectionID) ([]*model.McpConnectionSubscription, error) {
	stored, err := r.mcpConnectionSubscriptionQueries.FindMcpConnectionSubscriptions(ctx, connectionID)
	if err != nil {
		return nil, fmt.Errorf("failed to read subscriptions: %w", err)
	}

	out := make([]*model.McpConnectionSubscription, 0, len(stored))
	for _, sub := range stored {
		converted, err := r.subscriptionModel(ctx, sub)
		if err != nil {
			return nil, err
		}
		out = append(out, converted)
	}
	return out, nil
}

func (r *Resolver) subscriptionModel(ctx context.Context, sub *configuration.McpConnectionSubscription) (*model.McpConnectionSubscription, error) {
	keys, err := r.mcpConnectionTunnelKeyQueries.FindMcpConnectionTunnelKeys(ctx, sub.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to read tunnel keys: %w", err)
	}

	criteria := make([]*model.McpConnectionSubscriptionCriterion, 0, len(sub.Criteria))
	for _, c := range sub.Criteria {
		criteria = append(criteria, &model.McpConnectionSubscriptionCriterion{Name: c.Name, Value: c.Value})
	}

	tunnelKeys := make([]*model.McpConnectionTunnelKey, 0, len(keys))
	for _, key := range keys {
		tunnelKeys = append(tunnelKeys, tunnelKeyModel(key))
	}

	return &model.McpConnectionSubscription{
		ID:           sub.ID,
		ConnectionID: sub.ConnectionID,
		Name:         sub.Name,
		Criteria:     criteria,
		TunnelKeys:   tunnelKeys,
		CreatedAt:    sub.CreatedAt,
		UpdatedAt:    sub.UpdatedAt,
	}, nil
}

func tunnelKeyModel(key *configuration.McpConnectionTunnelKey) *model.McpConnectionTunnelKey {
	return &model.McpConnectionTunnelKey{
		ID:         key.ID,
		Attached:   key.SubscriptionID.HasValue(),
		Label:      key.Label,
		ExpiresAt:  optionalTimePtr(key.ExpiresAt),
		RevokedAt:  optionalTimePtr(key.RevokedAt),
		LastUsedAt: optionalTimePtr(key.LastUsedAt),
		CreatedAt:  key.CreatedAt,
	}
}

func optionalTimePtr(v optional.Optional[time.Time]) *time.Time {
	if !v.HasValue() {
		return nil
	}
	value := v.Value()
	return &value
}

// criteriaFromInput converts supplied criteria into their stored form.
func criteriaFromInput(in []*model.McpConnectionSubscriptionCriterionInput) []configuration.McpConnectionSubscriptionCriterion {
	out := make([]configuration.McpConnectionSubscriptionCriterion, 0, len(in))
	for _, c := range in {
		if c == nil {
			continue
		}
		out = append(out, configuration.McpConnectionSubscriptionCriterion{Name: c.Name, Value: c.Value})
	}
	return out
}

// applySubscriptionSettings reconciles a connection's subscriptions against the
// list a save supplied.
//
// The list is the whole set: an item with an id updates that subscription, an item
// without one creates a subscription, and a subscription the list leaves out is
// deleted. Its order means nothing, because subscriptions do not rank against each
// other.
//
// A nil list means the field was omitted and the subscriptions are left alone,
// which is what an update that only changes the connection's name wants.
func (r *Resolver) applySubscriptionSettings(
	ctx context.Context,
	connectionID configuration.McpConnectionID,
	settings []*model.McpConnectionSubscriptionSettings,
) error {
	if settings == nil {
		return nil
	}

	existing, err := r.mcpConnectionSubscriptionQueries.FindMcpConnectionSubscriptions(ctx, connectionID)
	if err != nil {
		return fmt.Errorf("failed to read the connection's subscriptions: %w", err)
	}

	known := make(map[configuration.McpConnectionSubscriptionID]bool, len(existing))
	for _, sub := range existing {
		known[sub.ID] = true
	}

	kept := make(map[configuration.McpConnectionSubscriptionID]bool, len(settings))
	for _, item := range settings {
		if item == nil {
			continue
		}

		id := item.ID.Value()
		if id == nil {
			created, err := r.mcpConnectionSubscriptionQueries.CreateMcpConnectionSubscription(ctx, &configuration.McpConnectionSubscriptionCreateParams{
				ConnectionID: connectionID,
				Name:         item.Name,
				Criteria:     criteriaFromInput(item.Criteria.Value()),
			})
			if err != nil {
				return fmt.Errorf("failed to create subscription %q: %w", item.Name, err)
			}
			if err := r.mcpTunnelStore.AttachTunnelKeys(ctx, created.ID, item.TunnelKeyIDs.Value()); err != nil {
				return err
			}
			continue
		}

		// Naming a subscription that is not this connection's would otherwise
		// reassign it by side effect.
		if !known[*id] {
			return fmt.Errorf("subscription %s does not belong to this connection", id.ExternalRepresentation())
		}
		kept[*id] = true

		err := r.mcpConnectionSubscriptionQueries.UpdateMcpConnectionSubscription(ctx, *id, &configuration.McpConnectionSubscriptionUpdateParams{
			Name:     optional.Of(item.Name),
			Criteria: optional.Of(criteriaFromInput(item.Criteria.Value())),
		})
		if err != nil {
			return fmt.Errorf("failed to update subscription %s: %w", id.ExternalRepresentation(), err)
		}
		if err := r.mcpTunnelStore.AttachTunnelKeys(ctx, *id, item.TunnelKeyIDs.Value()); err != nil {
			return err
		}
	}

	// Delete each subscription the list left out, and its keys.
	for _, sub := range existing {
		if kept[sub.ID] {
			continue
		}
		if err := r.mcpConnectionSubscriptionQueries.DeleteMcpConnectionSubscription(ctx, sub.ID); err != nil {
			return fmt.Errorf("failed to delete subscription %s: %w", sub.ID.ExternalRepresentation(), err)
		}
	}
	return nil
}
