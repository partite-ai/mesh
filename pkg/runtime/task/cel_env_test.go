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

// Lists and maps of the input compare by what they hold, on either side of
// ==, as CEL's own lists and maps do.
func TestCELEnvComparesListsAndMapsByContent(t *testing.T) {
	schema := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "tags", Type: &serializable.TList{Items: &serializable.TString{}}},
		{Name: "other", Type: &serializable.TList{Items: &serializable.TString{}}},
		{Name: "empty", Type: &serializable.TList{Items: &serializable.TString{}}},
		{Name: "obj", Type: &serializable.TMap{Properties: serializable.TProperties{{Name: "a", Type: &serializable.TString{}}}}},
		// A property with no type is dyn, so it compares with map literals.
		{Name: "any"},
	}}
	vars := map[string]any{
		"tags":  serializable.NewList(serializable.VString("a"), serializable.VString("b")),
		"other": serializable.NewList(serializable.VString("a"), serializable.VString("b")),
		"empty": serializable.NewList[serializable.Value](),
		"obj":   serializable.NewMap(serializable.ObjectProperty{Key: "a", Value: serializable.VString("x")}),
		"any":   serializable.NewMap(serializable.ObjectProperty{Key: "a", Value: serializable.VString("x")}),
	}
	for expr, want := range map[string]bool{
		`tags == ["a", "b"]`:      true,
		`["a", "b"] == tags`:      true,
		`tags == other`:           true,
		`tags == ["a"]`:           false,
		`tags == []`:              false,
		`empty == []`:             true,
		`[] == empty`:             true,
		`obj == obj`:              true,
		`any == {"a": "x"}`:       true,
		`{"a": "x"} == any`:       true,
		`any == {"a": "y"}`:       false,
		`"a" in any`:              true,
		`any.size() == 1`:         true,
		`any.exists(k, k == "a")`: true,
	} {
		if got := evalCEL(t, schema, expr, vars); got != want {
			t.Errorf("%s = %v, want %v", expr, got, want)
		}
	}
}

// Nested object types are named by the path to them. A nested a.b and a
// property a_b would get the same name, so one gets a number, and each is
// checked against its own fields.
func TestCELEnvNamesNestedObjectTypesApart(t *testing.T) {
	schema := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "input", Type: &serializable.TMap{Properties: serializable.TProperties{
			{Name: "a", Type: &serializable.TMap{Properties: serializable.TProperties{
				{Name: "b", Type: &serializable.TMap{Properties: serializable.TProperties{{Name: "inner", Type: &serializable.TString{}}}}},
			}}},
			{Name: "a_b", Type: &serializable.TMap{Properties: serializable.TProperties{{Name: "count", Type: &serializable.TNumber[serializable.VInt]{}}}}},
		}}},
	}}
	vars := map[string]any{"input": serializable.NewMap(
		serializable.ObjectProperty{Key: "a", Value: serializable.NewMap(serializable.ObjectProperty{Key: "b", Value: serializable.NewMap(
			serializable.ObjectProperty{Key: "inner", Value: serializable.VString("x")},
		)})},
		serializable.ObjectProperty{Key: "a_b", Value: serializable.NewMap(serializable.ObjectProperty{Key: "count", Value: serializable.VInt(2)})},
	)}
	if got := evalCEL(t, schema, `input.a.b.inner == "x"`, vars); got != true {
		t.Errorf("input.a.b.inner = %v, want true", got)
	}
	if got := evalCEL(t, schema, `input.a_b.count + 1 == 3`, vars); got != true {
		t.Errorf("input.a_b.count + 1 == 3 = %v, want true", got)
	}
}
