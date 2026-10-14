package trace_test

import (
	"encoding/json"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
	"testing"
)

func TestModelTraceRecordRejectsTrailingJSON(t *testing.T) {
	for _, suffix := range []string{` {}`, ` null`, ` trailing`} {
		record := &trace.ModelTraceRecord{Metadata: optional.Of(json.RawMessage(`{"version":1,"usage":{}}` + suffix))}
		if err := trace.ValidateModelTraceRecord(record); err == nil {
			t.Fatalf("trailing snapshot JSON accepted: %q", suffix)
		}
	}
}
