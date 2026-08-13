package binding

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
var _ traits.Indexer = &mapValue{}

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

func (mv *mapValue) Equal(other ref.Val) ref.Val {
	omv, ok := other.(*mapValue)
	if !ok {
		return types.False
	}
	if mv.value != omv.value {
		return types.False
	}
	return types.True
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
