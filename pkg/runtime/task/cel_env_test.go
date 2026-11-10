package task

import (
	"iter"
	"sync/atomic"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestCELEnvReadsSerializableValues(t *testing.T) {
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
			if got := evalCEL(t, tt.schema, tt.expr, tt.value); got != tt.want {
				t.Errorf("%s = %v, want %v", tt.expr, got, tt.want)
			}
		})
	}
}

// evalCEL evaluates expr in the environment newCELEnv makes for schema, with
// vars as the variables' values.
func evalCEL(t *testing.T, schema *serializable.TMap, expr string, vars map[string]any) any {
	t.Helper()
	env, err := newCELEnv(schema)
	if err != nil {
		t.Fatal(err)
	}
	ast, issues := env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		t.Fatal(issues.Err())
	}
	program, err := env.Program(ast)
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := program.Eval(vars)
	if err != nil {
		t.Fatalf("%s: %v", expr, err)
	}
	return out.Value()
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

func TestCELEnvNumbers(t *testing.T) {
	schema := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "price", Type: &serializable.TNumber[serializable.VFloat]{}},
		{Name: "count", Type: &serializable.TNumber[serializable.VInt]{}},
	}}
	vars := map[string]any{"price": serializable.VFloat(1.5), "count": serializable.VInt(2)}

	if got := evalCEL(t, schema, "price * 2.0", vars); got != 3.0 {
		t.Errorf("price * 2.0 = %v, want 3", got)
	}
	if got := evalCEL(t, schema, "count + 1", vars); got != int64(3) {
		t.Errorf("count + 1 = %v, want 3", got)
	}
}

// runningList is a list that counts its Items sequences still running.
type runningList struct {
	mockList
	running *atomic.Int32
}

func (l runningList) Items(err *error) iter.Seq2[int, serializable.Value] {
	return func(yield func(int, serializable.Value) bool) {
		l.running.Add(1)
		defer l.running.Add(-1)
		l.mockList.Items(err)(yield)
	}
}

func (l runningList) Encode(enc serializable.Encoder) {
	enc.List(l)
}

// An expression that stops iterating over a list early, as exists() does once
// it has its answer, leaves nothing reading the list.
func TestCELListIterationThatStopsEarlyFinishes(t *testing.T) {
	schema := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "input", Type: &serializable.TList{Items: &serializable.TString{}}},
	}}
	var running atomic.Int32
	list := runningList{
		mockList: mockList{values: []serializable.Value{serializable.VString("a"), serializable.VString("b"), serializable.VString("c")}},
		running:  &running,
	}
	if got := evalCEL(t, schema, `input.exists(x, x == "a")`, map[string]any{"input": list}); got != true {
		t.Fatalf("exists = %v, want true", got)
	}
	if n := running.Load(); n != 0 {
		t.Errorf("%d reads of the list are still running", n)
	}
}
