package converters

import (
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestSerializableValueScannerJSONNull(t *testing.T) {
	var value serializable.Value = serializable.VString("old")
	if err := SerializableValueScanner(&value).Scan([]byte("null")); err != nil {
		t.Fatal(err)
	}
	if value != nil {
		t.Fatalf("JSON null became %#v", value)
	}
}

func TestSerializableValueScannerKeepsNullString(t *testing.T) {
	var value serializable.Value
	if err := SerializableValueScanner(&value).Scan([]byte(`"null"`)); err != nil {
		t.Fatal(err)
	}
	encoded, err := serializable.AppendValueJSON(nil, value)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `"null"` {
		t.Fatalf("string changed: %s", encoded)
	}
}

func TestSerializableValueValuerRetainsSQLNull(t *testing.T) {
	value, err := SerializableValueValuer[serializable.Value](nil).Value()
	if err != nil {
		t.Fatal(err)
	}
	if value != nil {
		t.Fatalf("SQL NULL semantics changed: %#v", value)
	}
}
