package graph

import (
	"github.com/partite-ai/mesh/pkg/graph/generated"
	"testing"
)

func TestTraceModelUsageSchema(t *testing.T) {
	schema := generated.NewExecutableSchema(generated.Config{Resolvers: &Resolver{}}).Schema()
	for name, kind := range map[string]string{"tokensIn": "Int", "tokensOut": "Int", "tokensTotal": "Int", "tokensCacheRead": "Int", "tokensCacheWrite": "Int", "tokensReasoning": "Int", "costTotal": "Float", "metadata": "JSON", "costBreakdown": "JSON"} {
		field := schema.Types["TraceModel"].Fields.ForName(name)
		if field == nil || field.Type.String() != kind {
			t.Fatal("nullable usage schema field missing", name, field)
		}
	}
}
