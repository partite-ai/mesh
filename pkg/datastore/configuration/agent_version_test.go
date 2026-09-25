package configuration_test

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func tagNames(tags []*common.Tag) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		out = append(out, tag.Name+"="+tag.Value)
	}
	return out
}

// Tags pick the model an agent runs on, so a version keeps the ones it was
// written with: a new version copies them, and a version written with tags of
// its own keeps those instead.
func TestAnAgentVersionKeepsItsTags(t *testing.T) {
	ctx := context.Background()
	txDB := setup(t)
	agents := configuration.NewAgentQueries(txDB)
	versions := configuration.NewAgentVersionQueries(txDB)

	v1, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.AgentVersion, error) {
		agent, err := agents.CreateAgent(ctx, &configuration.AgentCreateParams{Name: "tagged"})
		if err != nil {
			return nil, err
		}
		return versions.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
			AgentID:          agent.ID,
			TaskInstructions: optional.Of("v1 instructions"),
			Tags:             optional.Of([]*common.Tag{{Name: "team", Value: "ui"}}),
			ModelComplexity:  optional.Of(model.ComplexityLow),
			InputMessageType: optional.Of(&serializable.TMap{}),
		})
	})
	if err != nil {
		t.Fatalf("create v1: %v", err)
	}
	if got := tagNames(v1.Tags); !sliceEq(got, []string{"team=ui"}) {
		t.Fatalf("v1 tags = %v, want the ones it was written with", got)
	}

	// A version that says nothing about tags takes the ones it follows.
	v2, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.AgentVersion, error) {
		return versions.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
			AgentID:          v1.AgentID,
			TaskInstructions: optional.Of("v2 instructions"),
		})
	})
	if err != nil {
		t.Fatalf("create v2: %v", err)
	}
	if got := tagNames(v2.Tags); !sliceEq(got, []string{"team=ui"}) {
		t.Errorf("v2 tags = %v, want the ones copied from v1", got)
	}

	// A version written with tags of its own keeps those, and leaves the ones
	// before it alone.
	v3, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.AgentVersion, error) {
		return versions.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
			AgentID: v1.AgentID,
			Tags:    optional.Of([]*common.Tag{{Name: "team", Value: "platform"}}),
		})
	})
	if err != nil {
		t.Fatalf("create v3: %v", err)
	}
	if got := tagNames(v3.Tags); !sliceEq(got, []string{"team=platform"}) {
		t.Errorf("v3 tags = %v, want the ones it was written with", got)
	}

	held, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*configuration.AgentVersion, error) {
		return versions.GetAgentVersion(ctx, v1.ID)
	})
	if err != nil {
		t.Fatalf("get v1: %v", err)
	}
	if got := tagNames(held.Tags); !sliceEq(got, []string{"team=ui"}) {
		t.Errorf("v1 tags = %v after later versions, want them unchanged", got)
	}
}
