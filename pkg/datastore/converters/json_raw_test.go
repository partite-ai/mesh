package converters

import (
	"encoding/json"
	"github.com/partite-ai/optional"
	"testing"
)

func TestJSONRawMessagePreservesBytes(t *testing.T) {
	for _, raw := range []string{`{ "a": 1 }`, `null`} {
		t.Run(raw, func(t *testing.T) {
			value, err := JSONValuer(json.RawMessage(raw)).Value()
			if err != nil {
				t.Fatal(err)
			}
			bytes, ok := value.([]byte)
			if !ok || string(bytes) != raw {
				t.Fatalf("raw JSON rewritten: %s", bytes)
			}
			var got json.RawMessage
			if err := JSONScanner(&got).Scan(bytes); err != nil {
				t.Fatal(err)
			}
			if got == nil || string(got) != raw {
				t.Fatalf("raw JSON lost on scan: %s", got)
			}
			bytes[0] = 'x'
			if string(got) != raw {
				t.Fatal("scan aliases driver bytes")
			}
		})
	}
}
func TestJSONRawMessageRejectsInvalidJSON(t *testing.T) {
	if _, err := JSONValuer(json.RawMessage(`invalid`)).Value(); err == nil {
		t.Fatal("invalid raw JSON accepted")
	}
	var value json.RawMessage
	if err := JSONScanner(&value).Scan(`invalid`); err == nil {
		t.Fatal("invalid stored JSON accepted")
	}
}

func TestJSONOptionalRawMessagePreservesNull(t *testing.T) {
	for _, raw := range []string{`{ "a": 1 }`, `null`} {
		wrapped := optional.Of(json.RawMessage(raw))
		value, err := JSONValuer(wrapped).Value()
		if err != nil {
			t.Fatal(err)
		}
		var got optional.Optional[json.RawMessage]
		if err := JSONScanner(&got).Scan(value); err != nil {
			t.Fatal(err)
		}
		if !got.HasValue() || string(got.Value()) != raw {
			t.Fatalf("optional raw evidence changed: %#v", got)
		}
	}
	var unknown optional.Optional[json.RawMessage]
	if err := JSONScanner(&unknown).Scan(nil); err != nil {
		t.Fatal(err)
	}
	value, err := JSONValuer(unknown).Value()
	if err != nil || value != nil || unknown.HasValue() {
		t.Fatal("SQL NULL became JSON null")
	}
}
