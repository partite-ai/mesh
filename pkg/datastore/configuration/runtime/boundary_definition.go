package runtime

import (
	"context"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/optional"
)

// BoundaryDefinitions reads and writes what boundaries are made of: their
// rules and modifications, as boundary.Definition holds them.
type BoundaryDefinitions struct {
	rules         configuration.BoundaryRuleQueries
	modifications configuration.BoundaryModificationQueries
	setTags       configuration.BoundaryModificationSetTagQueries
	setArguments  configuration.BoundaryModificationSetArgumentQueries
}

func NewBoundaryDefinitions(db *tx.DB) *BoundaryDefinitions {
	return &BoundaryDefinitions{
		rules:         configuration.NewBoundaryRuleQueries(db),
		modifications: configuration.NewBoundaryModificationQueries(db),
		setTags:       configuration.NewBoundaryModificationSetTagQueries(db),
		setArguments:  configuration.NewBoundaryModificationSetArgumentQueries(db),
	}
}

// Read is a stored boundary's definition.
func (d *BoundaryDefinitions) Read(ctx context.Context, stored *configuration.Boundary) (*boundary.Definition, error) {
	definition := &boundary.Definition{
		Name:        stored.Name,
		Description: stored.Description.Value(),
		ReportOnly:  stored.ReportOnly,
	}
	rules, err := d.rules.FindBoundaryRules(ctx, stored.ID)
	if err != nil {
		return nil, err
	}
	for _, rule := range rules {
		definition.Rules = append(definition.Rules, boundary.RuleDefinition{
			Name:       rule.Name,
			Action:     boundary.Action(rule.Action),
			When:       rule.WhenExpression.Value(),
			Effect:     boundary.Effect(rule.Effect),
			Message:    rule.Message.Value(),
			ReportOnly: rule.ReportOnly,
		})
	}

	modifications, err := d.modifications.FindBoundaryModifications(ctx, stored.ID)
	if err != nil {
		return nil, err
	}
	setTags, err := d.setTags.FindBoundaryModificationSetTags(ctx, stored.ID)
	if err != nil {
		return nil, err
	}
	setArguments, err := d.setArguments.FindBoundaryModificationSetArguments(ctx, stored.ID)
	if err != nil {
		return nil, err
	}
	for _, modification := range modifications {
		written := boundary.ModificationDefinition{
			Name:       modification.Name,
			Action:     boundary.Action(modification.Action),
			When:       modification.WhenExpression.Value(),
			SetTracing: modification.SetTracingExpression.Value(),
		}
		for _, tag := range setTags {
			if tag.ModificationID == modification.ID {
				if written.SetTags == nil {
					written.SetTags = map[string]string{}
				}
				written.SetTags[tag.Name] = tag.Expression
			}
		}
		for _, argument := range setArguments {
			if argument.ModificationID == modification.ID {
				if written.SetArguments == nil {
					written.SetArguments = map[string]string{}
				}
				written.SetArguments[argument.Name] = argument.Expression
			}
		}
		definition.Modifications = append(definition.Modifications, written)
	}
	return definition, nil
}

// Write replaces the rules and modifications of a stored boundary with
// definition's. The boundary's own fields are written with the boundary.
func (d *BoundaryDefinitions) Write(ctx context.Context, id configuration.BoundaryID, definition *boundary.Definition) error {
	if err := d.rules.DeleteBoundaryRules(ctx, id); err != nil {
		return err
	}
	if err := d.modifications.DeleteBoundaryModifications(ctx, id); err != nil {
		return err
	}
	for position, rule := range definition.Rules {
		_, err := d.rules.CreateBoundaryRule(ctx, id, position, rule.Name, string(rule.Action),
			nonEmpty(rule.When), string(rule.Effect), nonEmpty(rule.Message), rule.ReportOnly)
		if err != nil {
			return err
		}
	}
	for position, modification := range definition.Modifications {
		created, err := d.modifications.CreateBoundaryModification(ctx, id, position, modification.Name, string(modification.Action),
			nonEmpty(modification.When), nonEmpty(modification.SetTracing))
		if err != nil {
			return err
		}
		for name, expression := range modification.SetTags {
			if _, err := d.setTags.CreateBoundaryModificationSetTag(ctx, created.ID, name, expression); err != nil {
				return err
			}
		}
		for name, expression := range modification.SetArguments {
			if _, err := d.setArguments.CreateBoundaryModificationSetArgument(ctx, created.ID, name, expression); err != nil {
				return err
			}
		}
	}
	return nil
}

// nonEmpty is value, unset when it is empty.
func nonEmpty(value string) optional.Optional[string] {
	if value == "" {
		return optional.Uninitialized[string]()
	}
	return optional.Of(value)
}
