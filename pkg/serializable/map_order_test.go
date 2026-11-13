package serializable

import (
	"strings"
	"testing"
)

// ReadRawJSON keeps the order the keys were written in, so writing the value back
// gives the same bytes every time.
func TestReadRawJSONKeepsKeyOrder(t *testing.T) {
	const in = `{"zeta":1,"alpha":{"y":true,"b":"x","m":[{"k2":1,"k1":2}]},"mid":null}`
	v, err := ReadRawJSON(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ReadRawJSON() = %v", err)
	}
	for range 50 {
		out, err := AppendRawJSON(nil, v)
		if err != nil {
			t.Fatalf("AppendRawJSON() = %v", err)
		}
		if string(out) != in {
			t.Fatalf("AppendRawJSON() = %s; want %s", out, in)
		}
	}
}

// A Go map has no order, so ReadRawDeserializedJSON and AsVMap sort its keys.
func TestGoMapsReadWithSortedKeys(t *testing.T) {
	v, err := ReadRawDeserializedJSON(map[string]any{"c": 1.0, "a": map[string]any{"z": "z", "b": "b"}, "b": true})
	if err != nil {
		t.Fatalf("ReadRawDeserializedJSON() = %v", err)
	}
	out, _ := AppendRawJSON(nil, v)
	if want := `{"a":{"b":"b","z":"z"},"b":true,"c":1}`; string(out) != want {
		t.Errorf("ReadRawDeserializedJSON() wrote %s; want %s", out, want)
	}

	out, _ = AppendRawJSON(nil, AsVMap(map[string]Value{"y": VInt(1), "x": VInt(2)}))
	if want := `{"x":2,"y":1}`; string(out) != want {
		t.Errorf("AsVMap() wrote %s; want %s", out, want)
	}
}
