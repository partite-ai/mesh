package configuration_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

// A model set rule's match tags name each tag once, when the rule is made and
// when its tags are changed. Tags with different names, and no tags, are
// taken.
func TestAModelSetRuleNamesEachMatchTagOnce(t *testing.T) {
	db := setup(t)
	ctx := t.Context()
	rules := configuration.NewModelSetRuleQueries(db)
	type made struct {
		setID     configuration.ModelSetID
		profileID configuration.ModelProfileID
	}
	ids, err := tx.DoTx(ctx, db, nil, func(ctx context.Context) (made, error) {
		provider, err := configuration.NewModelProviderQueries(db).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name:           "anthropic",
			ProviderType:   configuration.ModelProviderTypeAnthropic,
			ProviderConfig: json.RawMessage(`{"apiKey":"sk-test"}`),
		})
		if err != nil {
			return made{}, err
		}
		profile, err := configuration.NewModelProfileQueries(db).CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
			Name:          "chat",
			ProviderID:    provider.ID,
			ProfileConfig: json.RawMessage(`{"model":"claude-sonnet-5","maxTokens":4096}`),
		})
		if err != nil {
			return made{}, err
		}
		set, err := configuration.NewModelSetQueries(db).CreateModelSet(ctx, &configuration.ModelSetCreateParams{Name: "default", DefaultModelProfileID: profile.ID})
		if err != nil {
			return made{}, err
		}
		return made{set.ID, profile.ID}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	order := 0
	create := func(tags []*common.Tag) (*configuration.ModelSetRule, error) {
		order++
		return tx.DoTx(ctx, db, nil, func(ctx context.Context) (*configuration.ModelSetRule, error) {
			return rules.CreateModelSetRule(ctx, &configuration.ModelSetRuleCreateParams{ModelSetID: ids.setID, ModelProfileID: ids.profileID, Order: order, MatchTags: tags})
		})
	}
	refused := func(err error) bool {
		var checkErr *modelg.CheckConstraintError
		return errors.As(err, &checkErr) && checkErr.ConstraintName == "chk_model_set_rule_match_tag_names"
	}

	repeated := []*common.Tag{{Name: "env", Value: "prod"}, {Name: "env", Value: "staging"}}
	if _, err := create(repeated); !refused(err) {
		t.Errorf("a rule naming env twice: %v, want it refused", err)
	}
	if _, err := create(nil); err != nil {
		t.Errorf("a rule with no match tags: %v", err)
	}
	rule, err := create([]*common.Tag{{Name: "env", Value: "prod"}, {Name: "team", Value: "support"}})
	if err != nil {
		t.Fatalf("a rule with two tags: %v", err)
	}
	_, err = tx.DoTx(ctx, db, nil, func(ctx context.Context) (*configuration.ModelSetRule, error) {
		return rules.UpdateModelSetRule(ctx, rule.ID, &configuration.ModelSetRuleUpdateParams{MatchTags: optional.Of(repeated)})
	})
	if !refused(err) {
		t.Errorf("changing a rule's tags to name env twice: %v, want it refused", err)
	}
}
