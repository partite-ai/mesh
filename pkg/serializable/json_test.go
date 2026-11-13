package serializable

import (
	"strings"
	"testing"
)

// The raw form makes no reference of what it reads: every object is a map with
// all its keys, so JSON Schema, OpenAPI and anything else that uses "$ref" or
// "$partite" for its own meaning is read and written back as it was sent.
func TestTheRawFormMakesNoReference(t *testing.T) {
	for _, in := range []string{
		`{"$ref":"resource://r1"}`,
		`{"$ref":"#/$defs/A","description":"x"}`,
		`{"$ref":"https://example.com/schemas/a.json"}`,
		`{"$partite":{"type":"reference","value":"resource://r1"}}`,
	} {
		v, err := ReadRawJSON(strings.NewReader(in))
		if err != nil {
			t.Fatalf("ReadRawJSON(%s): %v", in, err)
		}
		if _, ok := v.(VMap); !ok {
			t.Errorf("ReadRawJSON(%s) = %T, want a map", in, v)
		}
		if out, _ := AppendRawJSON(nil, v); string(out) != in {
			t.Errorf("ReadRawJSON(%s) wrote back %s", in, out)
		}
	}

	if n, _ := ReadRawJSON(strings.NewReader(`3`)); n != VFloat(3) {
		t.Errorf("3 read as %#v, want VFloat", n)
	}
	if out, _ := AppendRawJSON(nil, NewReference("resource", "r1")); string(out) != `{"$ref":"resource://r1"}` {
		t.Errorf("a reference is written as %s in the raw form", out)
	}
}

// The value form reads back exactly what it wrote: a reference is a reference,
// and a map is a map whatever keys it has, with the references inside it kept.
func TestTheValueFormReadsBackWhatItWrote(t *testing.T) {
	value := NewMap(
		ObjectProperty{Key: "file", Value: NewReference("attachment", "my report.pdf")},
		ObjectProperty{Key: "schema", Value: NewMap(ObjectProperty{Key: "$ref", Value: VString("resource://r1")})},
		ObjectProperty{Key: "escaped", Value: NewMap(
			ObjectProperty{Key: "$partite", Value: VString("theirs")},
			ObjectProperty{Key: "inner", Value: NewReference("resource", "r2")},
		)},
		ObjectProperty{Key: "list", Value: NewList[Value](NewReference("resource", "r3"), VString("text"))},
	)
	stored, err := AppendValueJSON(nil, value)
	if err != nil {
		t.Fatal(err)
	}
	read, err := ReadValueJSON(strings.NewReader(string(stored)))
	if err != nil {
		t.Fatalf("ReadValueJSON(%s): %v", stored, err)
	}

	file, _ := GetMapValue[VReference](read, "file")
	if file == nil || file.Type() != "attachment" || file.ID() != "my report.pdf" {
		t.Errorf("file = %#v, want the attachment reference", file)
	}
	schema, _ := GetMapValue[VMap](read, "schema")
	if ref, _ := GetMapValue[VString](schema, "$ref"); ref != "resource://r1" {
		t.Errorf("schema = %#v, want the map with its $ref", schema)
	}
	escaped, _ := GetMapValue[VMap](read, "escaped")
	if own, _ := GetMapValue[VString](escaped, "$partite"); own != "theirs" {
		t.Errorf("escaped = %#v, want the map with its own $partite key", escaped)
	}
	if inner, _ := GetMapValue[VReference](escaped, "inner"); inner == nil || inner.ID() != "r2" {
		t.Errorf("the reference inside the escaped map is %#v", inner)
	}
	again, _ := AppendValueJSON(nil, read)
	if string(again) != string(stored) {
		t.Errorf("read back and written again as %s, want %s", again, stored)
	}
}

// A "$partite" object is only ever written alone and with a known type, so
// reading anything else is an error rather than a guess.
func TestTheValueFormRefusesAnObjectItDidNotWrite(t *testing.T) {
	for _, in := range []string{
		`{"$partite":{"type":"reference","value":"resource://r1"},"x":1}`,
		`{"x":1,"$partite":{"type":"reference","value":"resource://r1"}}`,
		`{"$partite":{"type":"pointer","value":"resource://r1"}}`,
		`{"$partite":{"type":"raw","value":{},"extra":1}}`,
		`{"$partite":{"type":"raw","value":[1]}}`,
		`{"$partite":{"type":"reference","value":1}}`,
		`{"$partite":"resource://r1"}`,
	} {
		if v, err := ReadValueJSON(strings.NewReader(in)); err == nil {
			t.Errorf("ReadValueJSON(%s) = %#v, want an error", in, v)
		}
	}
}
