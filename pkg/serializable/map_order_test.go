package serializable

import (
	"strings"
	"testing"
)

// ReadJSON keeps the order the keys were written in, so writing the value back
// gives the same bytes every time.
func TestReadJSONKeepsKeyOrder(t *testing.T) {
	const in = `{"zeta":1,"alpha":{"y":true,"b":"x","m":[{"k2":1,"k1":2}]},"mid":null}`
	v, err := ReadJSON(strings.NewReader(in))
	if err != nil {
		t.Fatalf("ReadJSON() = %v", err)
	}
	for range 50 {
		out, err := AppendJSON(nil, v)
		if err != nil {
			t.Fatalf("AppendJSON() = %v", err)
		}
		if string(out) != in {
			t.Fatalf("AppendJSON() = %s; want %s", out, in)
		}
	}
}

// ReadJSON still reads numbers as VFloat and an object holding a "$ref" URL as
// a reference.
func TestReadJSONNumbersAndReferences(t *testing.T) {
	v, err := ReadJSON(strings.NewReader(`{"n":3,"ref":{"$ref":"artifact://abc"}}`))
	if err != nil {
		t.Fatalf("ReadJSON() = %v", err)
	}
	n, _ := v.(VMap).Get("n")
	if _, ok := n.(VFloat); !ok {
		t.Errorf("n is %T; want VFloat", n)
	}
	ref, _ := v.(VMap).Get("ref")
	r, ok := ref.(VReference)
	if !ok {
		t.Fatalf("ref is %T; want VReference", ref)
	}
	if r.Type() != "artifact" || r.ID() != "abc" {
		t.Errorf("ref = %s://%s; want artifact://abc", r.Type(), r.ID())
	}
}

// A Go map has no order, so ReadDeserializedJSON and AsVMap sort its keys.
func TestGoMapsReadWithSortedKeys(t *testing.T) {
	v, err := ReadDeserializedJSON(map[string]any{"c": 1.0, "a": map[string]any{"z": "z", "b": "b"}, "b": true})
	if err != nil {
		t.Fatalf("ReadDeserializedJSON() = %v", err)
	}
	out, _ := AppendJSON(nil, v)
	if want := `{"a":{"b":"b","z":"z"},"b":true,"c":1}`; string(out) != want {
		t.Errorf("ReadDeserializedJSON() wrote %s; want %s", out, want)
	}

	out, _ = AppendJSON(nil, AsVMap(map[string]Value{"y": VInt(1), "x": VInt(2)}))
	if want := `{"x":2,"y":1}`; string(out) != want {
		t.Errorf("AsVMap() wrote %s; want %s", out, want)
	}
}
