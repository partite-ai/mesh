package serde

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/partite-ai/mesh/pkg/serializable"
)

var registry sync.Map
var typesByName sync.Map

type registryEntry struct {
	key    string
	encode func(obj any) (serializable.Value, error)
	decode func(seri serializable.Value) (any, error)
}

func RegisterSerde[T any](serde Serde[T]) {
	typ := reflect.TypeFor[T]()
	prefix := ""
	nameTyp := typ
	for nameTyp.Kind() == reflect.Ptr {
		prefix += "*"
		nameTyp = nameTyp.Elem()
	}
	path := nameTyp.PkgPath()
	name := nameTyp.Name()
	if name == "" {
		panic("Serde type must have a name")
	}

	_, wasPresent := registry.LoadOrStore(typ, registryEntry{
		key: prefix + path + "." + name,
		encode: func(obj any) (serializable.Value, error) {
			return serde.Encode(obj.(T))
		},
		decode: func(seri serializable.Value) (any, error) {
			return serde.Decode(seri)
		},
	})

	if wasPresent {
		panic("Serde already registered for type " + typ.String())
	}

	typesByName.Store(prefix+path+"."+name, typ)
}

type Serde[T any] interface {
	Encode(obj T) (serializable.Value, error)
	Decode(seri serializable.Value) (T, error)
}

func Encode[T any](v T) (serializable.Value, error) {
	typ := reflect.TypeOf(v)
	if entry, ok := registry.Load(typ); ok {
		encoded, err := entry.(registryEntry).encode(v)
		if err != nil {
			return nil, err
		}

		return serializable.NewList[serializable.Value](
			serializable.VString(entry.(registryEntry).key),
			encoded,
		), nil
	}
	return nil, fmt.Errorf("no encoder registered for type %s", typ.String())
}

func Decode[T any](seri serializable.Value) (T, error) {
	var zero T
	list, ok := seri.(serializable.VList)
	if !ok {
		return zero, fmt.Errorf("expected serializable.VList, got %T", seri)
	}
	var err error
	var typeName serializable.VString
	var encodedValue serializable.Value
	encodedValueSet := false
	for i, item := range list.Items(&err) {
		switch i {
		case 0:
			typeName, ok = item.(serializable.VString)
			if !ok {
				return zero, fmt.Errorf("expected serializable.VString for type name, got %T", item)
			}
		case 1:
			encodedValue = item
			encodedValueSet = true
		default:
			return zero, fmt.Errorf("unexpected item in list at index %d", i)
		}
	}

	if !encodedValueSet {
		return zero, fmt.Errorf("encoded value not set in list")
	}

	typ, ok := typesByName.Load(string(typeName))
	if !ok {
		return zero, fmt.Errorf("no type registered for name %s", string(typeName))
	}

	entry, ok := registry.Load(typ)
	if !ok {
		return zero, fmt.Errorf("no decoder registered for type %s", typ)
	}

	decodeFunc := entry.(registryEntry).decode
	decoded, err := decodeFunc(encodedValue)
	if err != nil {
		return zero, fmt.Errorf("error decoding value: %w", err)
	}

	if reflect.TypeOf(decoded).AssignableTo(reflect.TypeFor[T]()) {
		return decoded.(T), nil
	}
	return zero, fmt.Errorf("decoded value type %T does not match expected type %T", decoded, zero)
}
