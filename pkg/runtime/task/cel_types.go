package task

import (
	"fmt"

	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// typeProvider provides the object types of a schema, and any other type from
// its registry, so options such as cel.OptionalTypes can register their types.
type typeProvider struct {
	*types.Registry
	objectTypes map[string]*serializable.TMap
	// typeNames is the name of each object type of the schema.
	typeNames map[*serializable.TMap]string
}

var _ types.Provider = &typeProvider{}

func newTypeProvider(root *serializable.TMap) (*typeProvider, error) {
	registry, err := types.NewRegistry()
	if err != nil {
		return nil, err
	}
	p := &typeProvider{Registry: registry, objectTypes: map[string]*serializable.TMap{}, typeNames: map[*serializable.TMap]string{}}
	p.nameObjectTypes(root, "T")
	return p, nil
}

// nameObjectTypes names each object type in m by the path of property names
// that leads to it. Two paths can give one name, such as a.b and a_b, so a
// name already taken gets a number.
func (p *typeProvider) nameObjectTypes(m serializable.Type, path string) {
	switch t := m.(type) {
	case *serializable.TMap:
		if _, named := p.typeNames[t]; named {
			return
		}
		name := path
		for n := 2; p.objectTypes[name] != nil; n++ {
			name = fmt.Sprintf("%s_%d", path, n)
		}
		p.objectTypes[name] = t
		p.typeNames[t] = name
		for _, property := range t.Properties {
			p.nameObjectTypes(property.Type, path+"_"+property.Name)
		}
	case *serializable.TList:
		p.nameObjectTypes(t.Items, path)
	}
}
func (p *typeProvider) FindIdent(identName string) (ref.Val, bool) {
	if _, ok := p.objectTypes[identName]; ok {
		return types.NewObjectType(identName), true
	}

	return p.Registry.FindIdent(identName)
}

func (p *typeProvider) FindStructType(structType string) (*types.Type, bool) {
	if _, ok := p.objectTypes[structType]; ok {
		return types.NewTypeTypeWithParam(types.NewObjectType(structType)), true
	}

	return p.Registry.FindStructType(structType)
}

func (p *typeProvider) FindStructFieldNames(structType string) ([]string, bool) {
	if t, ok := p.objectTypes[structType]; ok {
		return t.Properties.Names(), true
	}

	return p.Registry.FindStructFieldNames(structType)
}

func (p *typeProvider) FindStructFieldType(structType, fieldName string) (*types.FieldType, bool) {
	if t, ok := p.objectTypes[structType]; ok {
		if f := t.Properties.Get(fieldName); f != nil {
			return &types.FieldType{
				Type: p.celType(f.Type),
				IsSet: func(target any) bool {
					if target, ok := target.(serializable.VMap); ok {
						_, ok := target.Get(fieldName)
						return ok
					}
					return false
				},
				GetFrom: func(target any) (any, error) {
					if target, ok := target.(serializable.VMap); ok {
						if v, ok := target.Get(fieldName); ok {
							return v, nil
						}
						return nil, fmt.Errorf("field not set")
					}
					return nil, fmt.Errorf("target is not a map")
				},
			}, true
		}
		return nil, false
	}

	return p.Registry.FindStructFieldType(structType, fieldName)
}

func (p *typeProvider) NewValue(structType string, fields map[string]ref.Val) ref.Val {
	if _, ok := p.objectTypes[structType]; ok {
		return types.NewErr("unsupported")
	}
	return p.Registry.NewValue(structType, fields)
}

// celType is the CEL type of a type of the schema.
func (p *typeProvider) celType(st serializable.Type) *types.Type {
	switch st := st.(type) {
	case *serializable.TString:
		return types.StringType
	case *serializable.TBool:
		return types.BoolType
	case *serializable.TNumber[serializable.VInt]:
		return types.IntType
	case *serializable.TNumber[serializable.VFloat]:
		return types.DoubleType
	case *serializable.TList:
		return types.NewListType(p.celType(st.Items))
	case *serializable.TMap:
		return types.NewObjectType(p.typeNames[st])
	default:
		return types.DynType
	}
}

type typeAdapter struct{}

var _ types.Adapter = typeAdapter{}

func (a typeAdapter) NativeToValue(value interface{}) ref.Val {
	switch value := value.(type) {
	case serializable.VList:
		return &listValue{adapter: a, value: value}
	case serializable.VMap:
		return &mapValue{adapter: a, value: value}
	}
	return types.DefaultTypeAdapter.NativeToValue(value)
}
