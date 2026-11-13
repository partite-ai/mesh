package serializable

import "testing"

// A schema makes a reference of an object whose only key is "$ref", where it
// says one can be. Anything else there is refused.
func TestAReferenceTypeMakesAReferenceOfARefObject(t *testing.T) {
	ref := &TReference{}
	got, err := ref.Validate(NewMap(ObjectProperty{Key: "$ref", Value: VString("resource://r1")}))
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := got.(VReference); !ok || r.Type() != "resource" || r.ID() != "r1" {
		t.Fatalf("got %#v, want the reference resource://r1", got)
	}
	if again, err := ref.Validate(got); err != nil || again != got {
		t.Errorf("a reference checked again gave %#v, %v", again, err)
	}

	for name, value := range map[string]Value{
		"other keys":     NewMap(ObjectProperty{Key: "$ref", Value: VString("resource://r1")}, ObjectProperty{Key: "description", Value: VString("x")}),
		"not text":       NewMap(ObjectProperty{Key: "$ref", Value: VInt(1)}),
		"no $ref":        NewMap(ObjectProperty{Key: "id", Value: VString("r1")}),
		"a string":       VString("resource://r1"),
		"the wrong type": NewMap(ObjectProperty{Key: "$ref", Value: VString("attachment://a.txt")}),
	} {
		check := ref
		if name == "the wrong type" {
			check = &TReference{ReferenceType: "resource"}
		}
		if got, err := check.Validate(value); err == nil {
			t.Errorf("%s: got %#v, want a refusal", name, got)
		}
	}
}
