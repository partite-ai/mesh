package serializable

import (
	"math"
	"testing"
)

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

// String lengths are counted in characters, as JSON Schema counts them.
func TestAStringsLengthIsCountedInCharacters(t *testing.T) {
	limited := &TString{MinLength: Optional[int]{Value: 2, Set: true}, MaxLength: Optional[int]{Value: 3, Set: true}}
	for value, fits := range map[string]bool{
		"日本語":  true,
		"éé":   true,
		"日本語日": false,
		"🐈":    false,
	} {
		if _, err := limited.Validate(VString(value)); (err == nil) != fits {
			t.Errorf("%q: err = %v, want fits = %v", value, err, fits)
		}
	}
}

// An integer type takes a whole number, however it was read, and refuses a
// fraction or a number it can't hold, without changing it. A string type
// refuses a number.
func TestANumberIsTakenOnlyAsItsOwnValue(t *testing.T) {
	integer := &TNumber[VInt]{Maximum: Optional[VInt]{Value: 10, Set: true}}
	for _, value := range []Value{VInt(3), VFloat(3)} {
		if got, err := integer.Validate(value); err != nil || got != VInt(3) {
			t.Errorf("integer of %#v = %#v, %v; want 3", value, got, err)
		}
	}
	for _, value := range []Value{VFloat(1.5), VFloat(10.9), VFloat(1e300), VFloat(math.NaN()), VFloat(math.Inf(1))} {
		if got, err := integer.Validate(value); err == nil {
			t.Errorf("integer of %#v = %#v, want a refusal", value, got)
		}
	}
	if got, err := (&TNumber[VFloat]{}).Validate(VInt(3)); err != nil || got != VFloat(3) {
		t.Errorf("number of 3 = %#v, %v; want 3", got, err)
	}
	if got, err := (&TString{}).Validate(VInt(65)); err == nil {
		t.Errorf("string of 65 = %#v, want a refusal", got)
	}
}

// A map value is read as another type only when that keeps the value: a whole
// float as an integer, but not a fraction, and never a number as a string.
func TestAMapValueIsReadOnlyAsTheSameValue(t *testing.T) {
	m := NewMap(
		ObjectProperty{Key: "whole", Value: VFloat(6)},
		ObjectProperty{Key: "fraction", Value: VFloat(1.5)},
		ObjectProperty{Key: "number", Value: VInt(65)},
	)
	if got, ok := GetMapValue[int](m, "whole"); !ok || got != 6 {
		t.Errorf("whole = %d, %v; want 6", got, ok)
	}
	if got, ok := GetMapValue[int](m, "fraction"); ok {
		t.Errorf("fraction = %d, want it refused", got)
	}
	if got, ok := GetMapValue[int64](m, "number"); !ok || got != 65 {
		t.Errorf("number as int64 = %d, %v; want 65", got, ok)
	}
	if got, ok := GetMapValue[string](m, "number"); ok {
		t.Errorf("number as a string = %q, want it refused", got)
	}
}
