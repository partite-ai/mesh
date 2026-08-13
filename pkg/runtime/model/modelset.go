package model

import "context"

type Set interface {
	ModelFor(ctx context.Context, c Complexity, tags map[string]string) Model
}

type SimpleSet struct {
	models map[Complexity]Model
}

func NewSet(
	low Model,
	medium Model,
	high Model,
) *SimpleSet {
	return &SimpleSet{
		models: map[Complexity]Model{
			ComplexityLow:    low,
			ComplexityMedium: medium,
			ComplexityHigh:   high,
		},
	}
}

func (s *SimpleSet) ModelFor(ctx context.Context, c Complexity, tags map[string]string) Model {
	return s.models[c]
}
