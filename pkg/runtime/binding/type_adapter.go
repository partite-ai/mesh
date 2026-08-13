package binding

import (
	"fmt"

	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type typeProvider struct {
	objectTypes map[string]*serializable.TMap
}

var _ types.Provider = &typeProvider{}

func newTypeProvider(root *serializable.TMap) *typeProvider {
	objectTypes := make(map[string]*serializable.TMap)
	buildObjectTypeMap(root, "T", objectTypes)
	return &typeProvider{objectTypes: objectTypes}
}

func buildObjectTypeMap(m serializable.Type, typeName string, objectTypes map[string]*serializable.TMap) {
	switch t := m.(type) {
	case *serializable.TMap:
		objectTypes[typeName] = t
		for _, property := range t.Properties {
			buildObjectTypeMap(property.Type, typeName+"_"+property.Name, objectTypes)
		}
	case *serializable.TList:
		buildObjectTypeMap(t.Items, typeName, objectTypes)
	}
}
func (p *typeProvider) EnumValue(enumName string) ref.Val {
	return types.NewErr("enum %s not found", enumName)
}

func (p *typeProvider) FindIdent(identName string) (ref.Val, bool) {
	if _, ok := p.objectTypes[identName]; ok {
		return types.NewObjectType(identName), true
	}

	return nil, false
}

func (p *typeProvider) FindStructType(structType string) (*types.Type, bool) {
	if _, ok := p.objectTypes[structType]; ok {
		return types.NewTypeTypeWithParam(types.NewObjectType(structType)), true
	}

	return nil, false
}

func (p *typeProvider) FindStructFieldNames(structType string) ([]string, bool) {
	if t, ok := p.objectTypes[structType]; ok {
		return t.Properties.Names(), true
	}

	return nil, false
}

func (p *typeProvider) FindStructFieldType(structType, fieldName string) (*types.FieldType, bool) {
	if t, ok := p.objectTypes[structType]; ok {
		if f := t.Properties.Get(fieldName); f != nil {
			return &types.FieldType{
				Type: celTypeFromSchemaType(f.Type, structType+"_"+fieldName),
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
	}

	return nil, false
}

func (p *typeProvider) NewValue(structType string, fields map[string]ref.Val) ref.Val {
	return types.NewErr("unsupported")
}

func celTypeFromSchemaType(st serializable.Type, namePrefix string) *types.Type {
	switch st := st.(type) {
	case *serializable.TString:
		return types.StringType
	case *serializable.TBool:
		return types.BoolType
	case *serializable.TNumber[serializable.VInt]:
		return types.IntType
	case *serializable.TNumber[serializable.VFloat]:
		return types.IntType
	case *serializable.TList:
		return types.NewListType(celTypeFromSchemaType(st.Items, namePrefix))
	case *serializable.TMap:
		return types.NewObjectType(namePrefix)
	default:
		panic("unsupported type")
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
