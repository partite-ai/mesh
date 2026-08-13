package main

import (
	"slices"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

//go:generate quicktype -s schema schema/mesh.json -o defs.go

func (m *Message) toSchema() *serializable.TMap {
	if m == nil {
		return nil
	}
	props := make([]serializable.TProperty, 0, len(m.Properties))
	for k, v := range m.Properties {
		props = append(props, serializable.TProperty{
			Name:                   k,
			Required:               slices.Contains(m.Required, k),
			Type:                   v.toType().toSchema(),
			Description:            v.Description,
			GroundingConfiguration: (*serializable.GroundingConfiguration)(v.XPartiteGroundingConfig),
		})
	}
	return &serializable.TMap{
		Properties: props,
	}
}

func (e *Type) toSchema() serializable.Type {
	switch e.Type {
	case "string":
		return &serializable.TString{}
	case "number":
		return &serializable.TNumber[serializable.VFloat]{}
	case "integer":
		return &serializable.TNumber[serializable.VInt]{}
	case "boolean":
		return &serializable.TBool{}
	case "object":
		props := make([]serializable.TProperty, 0, len(e.Properties))
		for k, v := range e.Properties {
			props = append(props, serializable.TProperty{
				Name:                   k,
				Required:               slices.Contains(e.Required, k),
				Type:                   v.toType().toSchema(),
				Description:            v.Description,
				GroundingConfiguration: (*serializable.GroundingConfiguration)(v.XPartiteGroundingConfig),
			})
		}
		return &serializable.TMap{Properties: props}
	case "array":
		return &serializable.TList{Items: e.Items.toSchema()}
	default:
		panic("unknown type")
	}
}

func (e *ObjectPropertyType) toType() *Type {
	return &Type{
		Type:                    e.Type,
		Properties:              e.Properties,
		Required:                e.Required,
		Items:                   e.Items,
		XPartiteGroundingConfig: e.XPartiteGroundingConfig,
	}
}

func (c *Complexity) toModelComplexity() model.Complexity {
	if c == nil {
		return model.ComplexityLow
	}

	switch *c {
	case Low:
		return model.ComplexityLow
	case Medium:
		return model.ComplexityMedium
	case High:
		return model.ComplexityHigh
	default:
		panic("unknown complexity")
	}
}
