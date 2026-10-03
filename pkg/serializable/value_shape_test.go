package serializable

import (
	"reflect"
	"strings"
	"testing"
)

// as answers for an interface target as well as a concrete one: a value of the
// wrong shape reports no match, and a matching value resolves.
func TestAsResolvesInterfaceTargets(t *testing.T) {
	for _, target := range []reflect.Type{reflect.TypeFor[VMap](), reflect.TypeFor[VList](), reflect.TypeFor[VReference]()} {
		if target.Kind() != reflect.Interface {
			t.Fatalf("%v is not an interface, so this test no longer covers interface targets", target)
		}
	}

	if got, ok := as[VMap](VString("not a map")); ok {
		t.Errorf("as[VMap](VString) = %v, true; want no match", got)
	}
	if got, ok := as[VList](VInt(3)); ok {
		t.Errorf("as[VList](VInt) = %v, true; want no match", got)
	}
	if got, ok := as[VReference](VString("not a reference")); ok {
		t.Errorf("as[VReference](VString) = %v, true; want no match", got)
	}

	// Matching values resolve, by assertion and through the encoder.
	if _, ok := as[VMap](NewMap(ObjectProperty{Key: "a", Value: VString("b")})); !ok {
		t.Error("as[VMap](VMap) found no match")
	}
	if _, ok := as[VList](NewList[Value](VString("a"))); !ok {
		t.Error("as[VList](VList) found no match")
	}
	if _, ok := as[string](VString("a")); !ok {
		t.Error("as[string](VString) found no match")
	}
}

// Validate rejects a value whose shape does not match the schema, naming the
// property that did not fit.
func TestMapAndListValidateRejectWrongShapes(t *testing.T) {
	findings := &TMap{Properties: []TProperty{
		{Name: "rating", Type: &TNumber[VInt]{}, Required: true},
		{Name: "findings", Type: &TList{Items: &TMap{Properties: []TProperty{
			{Name: "evidence", Type: &TString{}, Required: true},
		}}}, Required: true},
	}}

	cases := []struct {
		name    string
		value   Value
		wantErr string
	}{
		{
			name:    "not a map at all",
			value:   VString("5"),
			wantErr: "value is not a map",
		},
		{
			name: "findings is a string",
			value: NewMap(
				ObjectProperty{Key: "rating", Value: VInt(5)},
				ObjectProperty{Key: "findings", Value: VString("none")},
			),
			wantErr: "property findings: value is not a list",
		},
		{
			name: "findings holds strings",
			value: NewMap(
				ObjectProperty{Key: "rating", Value: VInt(5)},
				ObjectProperty{Key: "findings", Value: NewList[Value](VString("missed the point"))},
			),
			wantErr: "value is not a map",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := findings.Validate(tc.value)
			if err == nil {
				t.Fatalf("Validate(%v) = nil error, want %q", tc.value, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate(%v) error = %q, want it to contain %q", tc.value, err, tc.wantErr)
			}
		})
	}

	valid := NewMap(
		ObjectProperty{Key: "rating", Value: VInt(5)},
		ObjectProperty{Key: "findings", Value: NewList[Value](NewMap(ObjectProperty{Key: "evidence", Value: VString("said so")}))},
	)
	if _, err := findings.Validate(valid); err != nil {
		t.Fatalf("Validate(well-shaped value) = %v, want no error", err)
	}
}
