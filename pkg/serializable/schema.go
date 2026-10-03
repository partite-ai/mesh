package serializable

import (
	"fmt"
	"maps"
	"reflect"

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

	if t.MinLength.Set && len(s) < t.MinLength.Value {
		return nil, fmt.Errorf("string is too short")
	}
	if t.MaxLength.Set && len(s) > t.MaxLength.Value {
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

func (t *TMap) Validate(value Value) (Value, error) {
	vm, ok := as[VMap](value)
	if !ok {
		return nil, fmt.Errorf("value is not a map")
	}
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
			continue
		}
		if converted, err := tProp.Validate(v); err != nil {
			return nil, fmt.Errorf("property %s: %w", k, err)
		} else {
			if sm, ok := vm.(settableMap); ok {
				sm.set(k, converted)
			} else {
				om := orderedMap{}
				for k, v := range vm.Items() {
					om = append(om, ObjectProperty{Key: k, Value: v})
				}
				om.set(k, converted)
				vm = om
			}
		}
	}
	for _, prop := range t.Properties {
		if prop.Required {
			if _, ok := present[prop.Name]; !ok {
				return nil, fmt.Errorf("missing required property %s", prop.Name)
			}
		}
	}
	return vm, nil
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

func (t *TList) Validate(value Value) (Value, error) {
	vl, ok := as[VList](value)
	if !ok {
		return nil, fmt.Errorf("value is not a list")
	}

	sl, ok := vl.(simpleList[Value])
	if !ok {
		sl = make(simpleList[Value], 0, vl.LengthHint())
		var err error
		for _, v := range vl.Items(&err) {
			sl = append(sl, v)
		}
		if err != nil {
			return nil, err
		}
	}

	for i, v := range sl {
		if converted, err := t.Items.Validate(v); err != nil {
			return nil, fmt.Errorf("item %d: %w", i, err)
		} else {
			sl[i] = converted
		}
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

func (t *TReference) Validate(value Value) (Value, error) {
	ref, ok := as[VReference](value)
	if !ok {
		return nil, fmt.Errorf("value is not a reference")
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

	targetType := reflect.TypeFor[T]()
	rv := reflect.ValueOf(v)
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
