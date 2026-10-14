package graph

import (
	"context"
	"encoding/json"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/optional"
	"strings"
	"testing"
)

func TestTraceUsageJSONShapeAndNumbers(t *testing.T) {
	resolver := (&Resolver{}).TraceModel()
	for _, field := range []func(context.Context, *trace.TraceModel) (any, error){resolver.Metadata, resolver.CostBreakdown} {
		value, err := field(t.Context(), &trace.TraceModel{})
		if err != nil || value != nil {
			t.Fatal("unknown JSON must be null", value, err)
		}
		for _, invalid := range []json.RawMessage{json.RawMessage(`[]`), json.RawMessage(`{} {}`), json.RawMessage(`{"broken":`)} {
			if _, err := field(t.Context(), &trace.TraceModel{Metadata: optional.Of(invalid), CostBreakdown: optional.Of(invalid)}); err == nil {
				t.Fatal("invalid JSON accepted", string(invalid))
			}
		}
		raw := json.RawMessage(`{"provider_metadata":{"id":9007199254740993},"known_zero":0,"unknown":null}`)
		value, err = field(t.Context(), &trace.TraceModel{Metadata: optional.Of(raw), CostBreakdown: optional.Of(raw)})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(encoded), "9007199254740993") || !strings.Contains(string(encoded), `"known_zero":0`) || !strings.Contains(string(encoded), `"unknown":null`) {
			t.Fatal("JSON structure or exact number lost", string(encoded))
		}
	}
}
