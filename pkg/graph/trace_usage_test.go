package graph

import (
	"context"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/optional"
	"math"
	"testing"
)

func TestTraceUsageGraphQLIntBounds(t *testing.T) {
	resolver := (&Resolver{}).TraceModel()
	fields := []func(context.Context, *trace.TraceModel) (*int, error){resolver.TokensIn, resolver.TokensOut, resolver.TokensTotal, resolver.TokensCacheRead, resolver.TokensCacheWrite, resolver.TokensReasoning}
	for _, value := range []int{0, math.MaxInt32, math.MaxInt32 + 1, -1} {
		row := &trace.TraceModel{TokensIn: optional.Of(value), TokensOut: optional.Of(value), TokensTotal: optional.Of(value), TokensCacheRead: optional.Of(value), TokensCacheWrite: optional.Of(value), TokensReasoning: optional.Of(value)}
		for _, field := range fields {
			got, err := field(context.Background(), row)
			if value < 0 || value > math.MaxInt32 {
				if err == nil {
					t.Fatal("invalid GraphQL count accepted", value)
				}
			} else if err != nil || got == nil || *got != value {
				t.Fatal("known count lost", value, got, err)
			}
		}
	}
	for _, field := range fields {
		got, err := field(context.Background(), &trace.TraceModel{})
		if err != nil || got != nil {
			t.Fatal("unknown count became zero", got, err)
		}
	}
}
