package binding

import (
	"fmt"
	"iter"
	"reflect"

	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type listValue struct {
	adapter types.Adapter
	value   serializable.VList
}

var _ ref.Val = &listValue{}
var _ traits.Adder = &listValue{}
var _ traits.Container = &listValue{}
var _ traits.Indexer = &listValue{}
var _ traits.Iterable = &listValue{}
var _ traits.Sizer = &listValue{}

func (lv *listValue) ConvertToNative(target reflect.Type) (any, error) {
	if reflect.TypeFor[serializable.VList]().AssignableTo(target) {
		return lv.value, nil
	}

	return nil, fmt.Errorf("type conversion error from list to '%v'", target)
}

func (lv *listValue) ConvertToType(target ref.Type) ref.Val {
	switch target {
	case types.ListType:
		return lv
	case types.TypeType:
		return types.ListType
	}
	return types.NewErr("unsupported type conversion from 'list' to '%v'", target)
}

func (lv *listValue) Equal(other ref.Val) ref.Val {
	olv, ok := other.(*listValue)
	if !ok {
		return types.False
	}
	if lv.value != olv.value {
		return types.False
	}
	return types.True
}

func (lv *listValue) Type() ref.Type {
	return types.ListType
}

func (lv *listValue) Value() interface{} {
	return lv.value
}

func (lv *listValue) Add(other ref.Val) ref.Val {
	ml := types.NewMutableList(lv.adapter)
	return ml.Add(lv).(traits.Adder).Add(other)
}

func (lv *listValue) Contains(val ref.Val) ref.Val {
	var err error
	for _, v := range lv.value.Items(&err) {
		item := lv.adapter.NativeToValue(v)
		cmp := item.Equal(val)
		b, ok := cmp.(types.Bool)
		if ok && b == types.True {
			return types.True
		}
	}
	if err != nil {
		return types.NewErr("%s", err.Error())
	}

	return types.False
}

func (lv *listValue) Get(index ref.Val) ref.Val {
	i, err := types.IndexOrError(index)
	if err != nil {
		return types.ValOrErr(index, "%s", err.Error())
	}
	v, err := serializable.ListGet(lv.value, i)
	if err != nil {
		return types.NewErr("%s", err.Error())
	}
	return lv.adapter.NativeToValue(v)
}

func (lv *listValue) Iterator() traits.Iterator {
	li := &listIterator{
		Val:     lv,
		adapter: lv.adapter,
	}
	li.next, _ = iter.Pull2(lv.value.Items(&li.err))
	return li
}

func (lv *listValue) Size() ref.Val {
	n, err := serializable.ListSize(lv.value)
	if err != nil {
		return types.NewErr("%s", err.Error())
	}
	return types.Int(n)
}

type listIterator struct {
	ref.Val

	adapter types.Adapter
	next    func() (int, serializable.Value, bool)

	err    error
	hasVal bool
	val    ref.Val
}

func (li *listIterator) HasNext() ref.Val {
	if li.hasVal {
		return types.True
	}
	_, v, ok := li.next()
	if !ok {
		if li.err != nil {
			return types.NewErr("%s", li.err.Error())
		}
		return types.False
	}
	li.hasVal = true
	li.val = li.adapter.NativeToValue(v)
	return types.True
}

func (li *listIterator) Next() ref.Val {
	n := li.HasNext()
	switch n {
	case types.True:
		li.hasVal = false
		return li.val
	case types.False:
		return nil
	default:
		return n
	}
}
