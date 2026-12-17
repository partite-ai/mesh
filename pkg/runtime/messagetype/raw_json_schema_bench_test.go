package messagetype

import (
	"encoding/json"
	"testing"
)

var benchmarkRawSchema = json.RawMessage(`{
	"$schema": "https://json-schema.org/draft/2020-12/schema",
	"type": "object",
	"properties": {
		"repository": {
			"type": "string",
			"description": "Owner and repository name in owner/repo format",
			"minLength": 3
		},
		"query": {
			"type": "string",
			"description": "Search query string"
		},
		"state": {
			"type": "string",
			"enum": ["open", "closed", "all"],
			"description": "Filter issues by state"
		},
		"labels": {
			"type": "array",
			"items": {"type": "string"},
			"description": "Optional list of label names"
		},
		"filters": {
			"type": "object",
			"properties": {
				"author": {"type": "string"},
				"assignee": {"type": "string"},
				"since": {"type": "string", "format": "date-time"}
			}
		},
		"per_page": {
			"type": "integer",
			"minimum": 1,
			"maximum": 100
		}
	},
	"required": ["repository", "query"],
	"additionalProperties": false
}`)

func BenchmarkMessageTypeFromRawJSONSchema(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		mt, err := MessageTypeFromRawJSONSchema(benchmarkRawSchema)
		if err != nil {
			b.Fatal(err)
		}
		_ = mt
	}
}
