package binding

import (
	"iter"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestCELBeing(t *testing.T) {
	tests := []struct {
		name   string
		schema *serializable.TMap
		value  map[string]any
		expr   string
		want   any
	}{
		{
			name: "simple",
			schema: &serializable.TMap{
				Properties: serializable.TProperties{
					{
						Name: "input",
						Type: &serializable.TString{},
					},
				},
			},
			value: map[string]any{
				"input": serializable.VString("hello"),
			},
			expr: "input",
			want: "hello",
		},
		{
			name: "nested",
			schema: &serializable.TMap{
				Properties: serializable.TProperties{
					{
						Name: "input",
						Type: &serializable.TMap{
							Properties: serializable.TProperties{
								{
									Name: "nested",
									Type: &serializable.TList{
										Items: &serializable.TString{},
									},
								},
							},
						},
					},
				},
			},
			value: map[string]any{
				"input": serializable.NewMap(
					serializable.ObjectProperty{Key: "nested", Value: serializable.NewList(serializable.VString("hello"))},
				),
			},
			expr: "input.nested[0]",
			want: "hello",
		},
		{
			name: "list_of_maps",
			schema: &serializable.TMap{
				Properties: serializable.TProperties{
					{
						Name: "input",
						Type: &serializable.TList{
							Items: &serializable.TMap{
								Properties: serializable.TProperties{
									{
										Name: "value",
										Type: &serializable.TString{},
									},
								},
							},
						},
					},
				},
			},
			value: map[string]any{
				"input": mockList{
					values: []serializable.Value{
						serializable.NewMap(serializable.ObjectProperty{Key: "value", Value: serializable.VString("item1")}),
						serializable.NewMap(serializable.ObjectProperty{Key: "value", Value: serializable.VString("item2")}),
					},
				},
			},
			expr: "input[1].value",
			want: "item2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := NewCELBinding[string](tt.expr, tt.schema)
			if err != nil {
				t.Fatalf("NewCELBinding() error = %v", err)
			}
			got, err := b.Eval(mockVariableProvider(tt.value))
			if err != nil {
				t.Fatalf("Eval() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("Eval() got = %v, want %v", got, tt.want)
			}
		})
	}
}

type mockVariableProvider map[string]any

func (m mockVariableProvider) Variable(name string) (any, bool) {
	v, ok := m[name]
	return v, ok
}

type mockList struct {
	values []serializable.Value
	err    error
}

var _ serializable.VList = mockList{}

func (m mockList) LengthHint() int {
	return len(m.values)
}

func (m mockList) Items(err *error) iter.Seq2[int, serializable.Value] {
	return func(yield func(int, serializable.Value) bool) {
		for i, item := range m.values {
			if !yield(i, item) {
				break
			}
		}
		if m.err != nil && err != nil {
			*err = m.err
		}
	}
}

func (m mockList) Encode(enc serializable.Encoder) {
	enc.List(m)
}

func TestCELBindingNumbers(t *testing.T) {
	schema := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "price", Type: &serializable.TNumber[serializable.VFloat]{}},
		{Name: "count", Type: &serializable.TNumber[serializable.VInt]{}},
	}}
	vars := mockVariableProvider{"price": serializable.VFloat(1.5), "count": serializable.VInt(2)}

	price, err := NewCELBinding[float64]("price * 2.0", schema)
	if err != nil {
		t.Fatalf("float field: %v", err)
	}
	if got, err := price.Eval(vars); err != nil || got != 3.0 {
		t.Errorf("price * 2.0 = %v, %v; want 3", got, err)
	}

	count, err := NewCELBinding[int64]("count + 1", schema)
	if err != nil {
		t.Fatalf("int field: %v", err)
	}
	if got, err := count.Eval(vars); err != nil || got != 3 {
		t.Errorf("count + 1 = %v, %v; want 3", got, err)
	}
}
