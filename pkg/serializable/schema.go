package serializable

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"unicode/utf8"

	"github.com/partite-ai/optional"
)

type Type interface {
	isType()
	Equal(Type) bool
	Validate(value Value) (Value, error)
	rawJsonSchema() Optional[[]byte]
}

type TString struct {
	MinLength Optional[int]
	MaxLength Optional[int]
	rawSchema Optional[[]byte]
}

func (t *TString) isType() {}

func (t *TString) Equal(other Type) bool {
	if ot, ok := other.(*TString); ok {
		return t.MinLength == ot.MinLength && t.MaxLength == ot.MaxLength
	}
	return false
}

func (t *TString) Validate(value Value) (Value, error) {
	s, ok := as[string](value)
	if !ok {
		return nil, fmt.Errorf("value is not a string")
	}

	// JSON Schema lengths count characters, not bytes.
	length := utf8.RuneCountInString(s)
	if t.MinLength.Set && length < t.MinLength.Value {
		return nil, fmt.Errorf("string is too short")
	}
	if t.MaxLength.Set && length > t.MaxLength.Value {
		return nil, fmt.Errorf("string is too long")
	}
	return value, nil
}

func (t *TString) rawJsonSchema() Optional[[]byte] {
	return t.rawSchema
}

type Optional[T any] struct {
	Value T
	Set   bool
}

type TNumber[VT NumericValue] struct {
	Minimum Optional[VT]
	Maximum Optional[VT]

	ExclusiveMinimum Optional[VT]
	ExclusiveMaximum Optional[VT]
	rawSchema        Optional[[]byte]
}

func (t *TNumber[VT]) isType() {}

func (t *TNumber[VT]) Equal(other Type) bool {
	if ot, ok := other.(*TNumber[VT]); ok {
		return t.Minimum == ot.Minimum && t.Maximum == ot.Maximum && t.ExclusiveMinimum == ot.ExclusiveMinimum && t.ExclusiveMaximum == ot.ExclusiveMaximum
	}
	return false
}

func (t *TNumber[VT]) Validate(value Value) (Value, error) {
	n, ok := as[VT](value)
	if !ok {
		if i, ok := value.(VInt); ok {
			n = VT(i)
		} else if f, ok := value.(VFloat); ok {
			// An integer type takes only a whole number it can hold.
			if _, integer := any(n).(VInt); integer && (float64(f) != math.Trunc(float64(f)) || f < math.MinInt64 || f >= math.MaxInt64) {
				return nil, fmt.Errorf("value is not an integer")
			}
			n = VT(f)
		} else {
			return nil, fmt.Errorf("value is not a number")
		}
	}
	if t.Minimum.Set && !(n >= t.Minimum.Value) {
		return nil, fmt.Errorf("number is less than minimum")
	}
	if t.ExclusiveMinimum.Set && !(n > t.ExclusiveMinimum.Value) {
		return nil, fmt.Errorf("number is not greater than exclusive minimum")
	}
	if t.Maximum.Set && !(n <= t.Maximum.Value) {
		return nil, fmt.Errorf("number is greater than maximum")
	}
	if t.ExclusiveMaximum.Set && !(n < t.ExclusiveMaximum.Value) {
		return nil, fmt.Errorf("number is not less than exclusive maximum")
	}
	return n, nil
}

func (t *TNumber[VT]) rawJsonSchema() Optional[[]byte] {
	return t.rawSchema
}

type TBool struct {
	rawSchema Optional[[]byte]
}

func (t *TBool) isType() {}

func (t *TBool) Equal(other Type) bool {
	_, ok := other.(*TBool)
	return ok
}

func (t *TBool) Validate(value Value) (Value, error) {
	_, ok := as[bool](value)
	if !ok {
		return nil, fmt.Errorf("value is not a boolean")
	}
	return value, nil
}

func (t *TBool) rawJsonSchema() Optional[[]byte] {
	return t.rawSchema
}

type TProperty struct {
	Type
	Name                   string
	Required               bool
	Description            string
	GroundingConfiguration *GroundingConfiguration
}

type GroundingConfiguration struct {
	Enabled              bool
	MinimumCitationCount int
	ValidateText         bool
	PreserveCitations    bool
}

type TProperties []TProperty

func (t TProperties) Get(name string) *TProperty {
	for _, prop := range t {
		if prop.Name == name {
			return &prop
		}
	}
	return nil
}

func (t TProperties) Names() []string {
	names := make([]string, len(t))
	for i, prop := range t {
		names[i] = prop.Name
	}
	return names
}

type TMap struct {
	Properties           TProperties
	AdditionalProperties optional.Optional[bool]
	rawSchema            Optional[[]byte]
}

func (t *TMap) isType() {}

func (t *TMap) Equal(other Type) bool {
	ot, ok := other.(*TMap)
	if !ok {
		return false
	}

	tProps := make(map[string]TProperty, len(t.Properties))
	for _, p := range t.Properties {
		tProps[p.Name] = p
	}
	otProps := make(map[string]TProperty, len(ot.Properties))
	for _, p := range ot.Properties {
		otProps[p.Name] = p
	}

	if !maps.EqualFunc(tProps, otProps, func(v TProperty, ov TProperty) bool {
		return v.Type.Equal(ov.Type) && v.Description == ov.Description && v.Required == ov.Required
	}) {
		return false
	}

	return t.AdditionalProperties == ot.AdditionalProperties
}

// Validate returns a new map of what it checked. The map it was given is left
// as it was.
func (t *TMap) Validate(value Value) (Value, error) {
	vm, ok := as[VMap](value)
	if !ok {
		return nil, fmt.Errorf("value is not a map")
	}
	checked := newOrderedMap(0)
	present := make(map[string]struct{})
	for k, v := range vm.Items() {
		present[k] = struct{}{}
		var tProp *TProperty
		for _, prop := range t.Properties {
			if prop.Name == k {
				tProp = &prop
				break
			}
		}
		if tProp == nil {
			if !t.AdditionalProperties.Value() {
				return nil, fmt.Errorf("unexpected property %s", k)
			}
			checked.set(k, v)
			continue
		}
		converted, err := tProp.Validate(v)
		if err != nil {
			return nil, fmt.Errorf("property %s: %w", k, err)
		}
		checked.set(k, converted)
	}
	for _, prop := range t.Properties {
		if prop.Required {
			if _, ok := present[prop.Name]; !ok {
				return nil, fmt.Errorf("missing required property %s", prop.Name)
			}
		}
	}
	return checked, nil
}

func (t *TMap) rawJsonSchema() Optional[[]byte] {
	return t.rawSchema
}

type TList struct {
	Items     Type
	MinItems  Optional[int]
	MaxItems  Optional[int]
	rawSchema Optional[[]byte]
}

func (t *TList) isType() {}

func (t *TList) Equal(other Type) bool {
	ot, ok := other.(*TList)
	if !ok {
		return false
	}
	return t.Items.Equal(ot.Items) && t.MinItems == ot.MinItems && t.MaxItems == ot.MaxItems
}

// Validate returns a new list of what it checked. The list it was given is
// left as it was.
func (t *TList) Validate(value Value) (Value, error) {
	vl, ok := as[VList](value)
	if !ok {
		return nil, fmt.Errorf("value is not a list")
	}

	sl := make(simpleList[Value], 0, vl.LengthHint())
	var iterErr error
	for i, v := range vl.Items(&iterErr) {
		converted, err := t.Items.Validate(v)
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		}
		sl = append(sl, converted)
	}
	if iterErr != nil {
		return nil, iterErr
	}

	if t.MinItems.Set && len(sl) < t.MinItems.Value {
		return nil, fmt.Errorf("too few items: %d", len(sl))
	}
	if t.MaxItems.Set && len(sl) > t.MaxItems.Value {
		return nil, fmt.Errorf("too many items: %d", len(sl))
	}
	return sl, nil
}

func (t *TList) rawJsonSchema() Optional[[]byte] {
	return t.rawSchema
}

type TReference struct {
	ReferenceType string
	rawSchema     Optional[[]byte]
}

func (t *TReference) isType() {}

func (t *TReference) Equal(other Type) bool {
	ot, ok := other.(*TReference)
	if !ok {
		return false
	}
	return t.ReferenceType == ot.ReferenceType
}

// Validate makes a reference of an object whose only key is "$ref", which is
// how a reference is written in raw JSON. Only a schema makes a reference of
// what was read, and only where it says one can be.
func (t *TReference) Validate(value Value) (Value, error) {
	ref, ok := as[VReference](value)
	if !ok {
		m, isMap := as[VMap](value)
		if !isMap {
			return nil, fmt.Errorf("value is not a reference")
		}
		keys := 0
		for range m.Items() {
			keys++
		}
		text, isText := m.Get("$ref")
		refText, isString := text.(VString)
		if !isText || !isString || keys != 1 {
			return nil, fmt.Errorf("value is not a reference")
		}
		ref = parseReference(string(refText))
	}

	if t.ReferenceType != "" {
		if ref.Type() != t.ReferenceType {
			return nil, fmt.Errorf("expected reference type to be %s", t.ReferenceType)
		}
	}

	return ref, nil
}

func (t *TReference) rawJsonSchema() Optional[[]byte] {
	return t.rawSchema
}

func as[T any](v Value) (T, bool) {
	var t T
	if v == nil {
		return t, false
	}
	if t, ok := v.(T); ok {
		return t, true
	}

	var c captureEncoder
	v.Encode(&c)
	if t, ok := c.val.(T); ok {
		return t, true
	}

	// reflect would also turn a float into an integer, dropping the fraction,
	// and an integer into the string of one rune. Only conversions that keep
	// the value are made: a float becomes an integer only when it is a whole
	// number an int64 holds.
	targetType := reflect.TypeFor[T]()
	rv := reflect.ValueOf(v)
	from, to := rv.Kind(), targetType.Kind()
	if from == reflect.Float32 || from == reflect.Float64 {
		f := rv.Float()
		if to >= reflect.Int && to <= reflect.Uint64 && (f != math.Trunc(f) || f < math.MinInt64 || f >= math.MaxInt64) {
			return t, false
		}
	}
	if to == reflect.String && from != reflect.String {
		return t, false
	}
	if rv.Type().ConvertibleTo(targetType) {
		t = rv.Convert(targetType).Interface().(T)
		return t, true
	}
	return t, false
}

type captureEncoder struct {
	val any
}

func (e *captureEncoder) String(s string) {
	e.val = s
}

func (e *captureEncoder) Int(i int) {
	e.val = i
}

func (e *captureEncoder) Float(f float64) {
	e.val = f
}

func (e *captureEncoder) Bool(b bool) {
	e.val = b
}

func (e *captureEncoder) List(l VList) {
	e.val = l
}

func (e *captureEncoder) Map(m VMap) {
	e.val = m
}

func (e *captureEncoder) Reference(ref VReference) {
	e.val = ref
}
