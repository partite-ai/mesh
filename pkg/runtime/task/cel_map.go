package task

import (
	"fmt"
	"reflect"

	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type mapValue struct {
	adapter types.Adapter
	value   serializable.VMap
}

var _ ref.Val = &mapValue{}
var _ traits.FieldTester = &mapValue{}
var _ traits.Mapper = &mapValue{}

func (mv *mapValue) ConvertToNative(target reflect.Type) (interface{}, error) {
	if reflect.TypeFor[serializable.VMap]().AssignableTo(target) {
		return mv.value, nil
	}

	return nil, fmt.Errorf("type conversion error from map to '%v'", target)
}

func (mv *mapValue) ConvertToType(target ref.Type) ref.Val {
	switch target {
	case types.MapType:
		return mv
	case types.TypeType:
		return types.MapType
	}
	return types.NewErr("unsupported type conversion from 'map' to '%v'", target)
}

// Equal compares the map's entries with another map's, as CEL compares
// maps.
func (mv *mapValue) Equal(other ref.Val) ref.Val {
	entries := map[ref.Val]ref.Val{}
	for key, value := range mv.value.Items() {
		entries[types.String(key)] = mv.adapter.NativeToValue(value)
	}
	return types.NewRefValMap(mv.adapter, entries).Equal(other)
}

func (mv *mapValue) Contains(key ref.Val) ref.Val {
	_, found := mv.Find(key)
	return types.Bool(found)
}

func (mv *mapValue) Find(key ref.Val) (ref.Val, bool) {
	name, ok := key.(types.String)
	if !ok {
		return nil, false
	}
	value, found := mv.value.Get(string(name))
	if !found {
		return nil, false
	}
	return mv.adapter.NativeToValue(value), true
}

func (mv *mapValue) Iterator() traits.Iterator {
	var keys []ref.Val
	for key := range mv.value.Items() {
		keys = append(keys, types.String(key))
	}
	return types.NewRefValList(mv.adapter, keys).Iterator()
}

func (mv *mapValue) Size() ref.Val {
	n := 0
	for range mv.value.Items() {
		n++
	}
	return types.Int(n)
}

func (mv *mapValue) Type() ref.Type {
	return types.MapType
}

func (mv *mapValue) Value() interface{} {
	return mv.value
}

func (mv *mapValue) Get(index ref.Val) ref.Val {
	key, ok := index.(types.String)
	if !ok {
		return nil
	}

	if value, found := mv.value.Get(string(key)); found {
		return mv.adapter.NativeToValue(value)
	}

	return nil
}

func (mv *mapValue) IsSet(field ref.Val) ref.Val {
	key, ok := field.(types.String)
	if !ok {
		return nil
	}
	if _, found := mv.value.Get(string(key)); found {
		return types.True
	}
	return types.False
}
