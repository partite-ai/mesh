package boundary

import (
	"cmp"
	"math"
	"reflect"
	"slices"
	"unicode/utf8"

	"github.com/google/cel-go/checker"
	"github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/overloads"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
)

// inputCost is a checker.CostEstimator that knows the sizes of the variables
// of one evaluation. With them, CEL's estimate bounds what that evaluation
// can cost, so an expression over the limit is refused before it runs and
// can't build a huge string first.
type inputCost struct {
	vars map[string]any
	// nestedSizes are the check's nestedSize of each map or slice measured,
	// shared by the expressions of one check.
	nestedSizes map[nestedValue]uint64
}

// nestedValue is a map or slice whose nestedSize is kept: where it is held,
// and its length, since slices of one array start at one place.
type nestedValue struct {
	pointer uintptr
	length  int
}

// entries is a path element that reads the items of a list or the values of
// a map, for an index whose operand's type isn't known.
const entries = "@entries"

// formattedNumberSize bounds the text of a number that format writes: a
// double with the largest exponent and a precision of 100.
const formattedNumberSize = 420

func (c inputCost) EstimateSize(node checker.AstNode) *checker.SizeEstimate {
	values, ok := c.valuesAt(node.Path())
	if !ok {
		return nil
	}
	var largest uint64
	for _, v := range values {
		largest = max(largest, sizeOf(v))
	}
	return &checker.SizeEstimate{Min: 0, Max: largest}
}

func (c inputCost) EstimateCallCost(function, overloadID string, target *checker.AstNode, args []checker.AstNode) *checker.CallEstimate {
	switch overloadID {
	case overloads.Equals, overloads.NotEquals:
		if len(args) != 2 {
			return nil
		}
		return c.comparisonCost(args[0], args[1], 1)
	case overloads.InList:
		if len(args) != 2 {
			return nil
		}
		items, ok := c.largestSize(args[1])
		if !ok {
			return nil
		}
		return c.comparisonCost(args[0], args[1], items)
	case "list_only":
		if target == nil {
			return nil
		}
		est := &checker.CallEstimate{CostEstimate: checker.CostEstimate{Min: 1, Max: 1}}
		if values, ok := c.valuesAt(append(append([]string{}, (*target).Path()...), "@items")); ok {
			var largest uint64
			for _, v := range values {
				largest = max(largest, sizeOf(v))
			}
			est.ResultSize = &checker.SizeEstimate{Min: 0, Max: largest}
		}
		return est
	case "string_format":
		if target == nil || len(args) != 1 {
			return nil
		}
		return c.formatCost(*target, args[0])
	}
	return nil
}

// comparisonCost bounds comparing value with other times times. Comparing
// two values reads at most what the smaller holds, at any depth. CEL charges
// a list or a map by its entries alone, however much they hold. It returns
// nil, leaving CEL's own estimate, when neither value is one it can find.
func (c inputCost) comparisonCost(value, other checker.AstNode, times uint64) *checker.CallEstimate {
	smallest := uint64(math.MaxUint64)
	found := false
	for _, node := range []checker.AstNode{value, other} {
		values, ok := c.valuesAt(node.Path())
		if !ok {
			continue
		}
		var largest uint64
		for _, v := range values {
			largest = max(largest, c.nestedSize(v))
		}
		smallest = min(smallest, largest)
		found = true
	}
	if !found {
		return nil
	}
	times = max(times, 1)
	if smallest > math.MaxUint64/times {
		return &checker.CallEstimate{CostEstimate: checker.CostEstimate{Min: 1, Max: math.MaxUint64}}
	}
	return &checker.CallEstimate{CostEstimate: checker.CostEstimate{Min: 1, Max: smallest * times}}
}

// largestSize is the largest size, as size() reads it, of the values node can
// be.
func (c inputCost) largestSize(node checker.AstNode) (uint64, bool) {
	if size := node.ComputedSize(); size != nil {
		return size.Max, true
	}
	if size := c.EstimateSize(node); size != nil {
		return size.Max, true
	}
	return 0, false
}

// nestedSize is how much comparing v with an equal value reads: one for v
// and for each value it holds, at any depth, and a tenth of a string's
// length, as CEL charges for comparing strings.
func (c inputCost) nestedSize(v any) uint64 {
	rv := plain(v)
	switch {
	case !rv.IsValid():
		return 1
	case rv.Kind() == reflect.String:
		return 1 + uint64(rv.Len())/10
	case rv.Kind() != reflect.Slice && rv.Kind() != reflect.Map:
		return 1
	}
	if rv.Len() == 0 {
		return 1
	}
	key := nestedValue{pointer: rv.Pointer(), length: rv.Len()}
	if size, ok := c.nestedSizes[key]; ok {
		return size
	}
	size := uint64(1)
	if rv.Kind() == reflect.Slice {
		for i := range rv.Len() {
			size = addSizes(size, c.nestedSize(rv.Index(i).Interface()))
		}
	} else {
		for iter := rv.MapRange(); iter.Next(); {
			size = addSizes(size, addSizes(c.nestedSize(iter.Key().Interface()), c.nestedSize(iter.Value().Interface())))
		}
	}
	if c.nestedSizes != nil {
		c.nestedSizes[key] = size
	}
	return size
}

// formatCost bounds string.format(list). Each clause takes at least two
// characters of the format string and writes one element of the list, so the
// result is at most the format string plus one element's text for each
// clause. CEL charges format only by its format string and leaves the result
// size unknown.
func (c inputCost) formatCost(format, list checker.AstNode) *checker.CallEstimate {
	unbounded := &checker.CallEstimate{CostEstimate: checker.CostEstimate{Min: 0, Max: math.MaxUint64}}
	formatSize := format.ComputedSize()
	if formatSize == nil {
		formatSize = c.EstimateSize(format)
	}
	if formatSize == nil {
		return unbounded
	}
	elements, ok := c.formattedElementSizes(list)
	if !ok {
		return unbounded
	}
	clauses := formatSize.Max / 2
	var written uint64
	for i, size := range elements {
		if uint64(i) >= clauses {
			break
		}
		written = addSizes(written, size)
	}
	result := addSizes(formatSize.Max, written)
	traversal := uint64(math.Ceil(float64(formatSize.Max) * 0.1))
	return &checker.CallEstimate{
		CostEstimate: checker.CostEstimate{Min: 0, Max: addSizes(traversal, result)},
		ResultSize:   &checker.SizeEstimate{Min: 0, Max: result},
	}
}

// formattedElementSizes returns a bound on the text of each element of a
// list given to format, largest first, since which elements the clauses
// write isn't known. It knows a list read from the
// variables, and a list written out in the expression whose elements are
// constants or read from the variables.
func (c inputCost) formattedElementSizes(list checker.AstNode) ([]uint64, bool) {
	if path := list.Path(); path != nil {
		values, ok := c.valuesAt(append(append([]string{}, path...), "@items"))
		if !ok {
			return nil, false
		}
		var sizes []uint64
		for _, v := range values {
			size, ok := formattedSize(v)
			if !ok {
				return nil, false
			}
			sizes = append(sizes, size)
		}
		slices.SortFunc(sizes, func(a, b uint64) int { return cmp.Compare(b, a) })
		return sizes, true
	}
	expr := list.Expr()
	if expr == nil || expr.Kind() != ast.ListKind {
		return nil, false
	}
	var sizes []uint64
	for _, element := range expr.AsList().Elements() {
		size, ok := c.formattedExprSize(element)
		if !ok {
			return nil, false
		}
		sizes = append(sizes, size)
	}
	slices.SortFunc(sizes, func(a, b uint64) int { return cmp.Compare(b, a) })
	return sizes, true
}

// formattedExprSize bounds the text of one element of a list written out in
// an expression.
func (c inputCost) formattedExprSize(e ast.Expr) (uint64, bool) {
	if e.Kind() == ast.LiteralKind {
		return formattedSize(e.AsLiteral().Value())
	}
	path, ok := exprPath(e)
	if !ok {
		return 0, false
	}
	values, ok := c.valuesAt(path)
	if !ok {
		return 0, false
	}
	var largest uint64
	for _, v := range values {
		size, ok := formattedSize(v)
		if !ok {
			return 0, false
		}
		largest = max(largest, size)
	}
	return largest, true
}

// exprPath is the path of an expression that reads a variable, its fields
// and its entries.
func exprPath(e ast.Expr) ([]string, bool) {
	switch e.Kind() {
	case ast.IdentKind:
		return []string{e.AsIdent()}, true
	case ast.SelectKind:
		sel := e.AsSelect()
		if sel.IsTestOnly() {
			return nil, false
		}
		path, ok := exprPath(sel.Operand())
		return append(path, sel.FieldName()), ok
	case ast.CallKind:
		call := e.AsCall()
		if call.FunctionName() != "_[_]" || len(call.Args()) != 2 {
			return nil, false
		}
		path, ok := exprPath(call.Args()[0])
		return append(path, entries), ok
	}
	return nil, false
}

// valuesAt returns every value that a path can reach in the variables. A
// path element after the variable is a field or a map key, @items, @keys,
// @values or entries. It returns false for a path it can't follow.
func (c inputCost) valuesAt(path []string) ([]any, bool) {
	if len(path) == 0 {
		return nil, false
	}
	v, ok := c.vars[path[0]]
	if !ok {
		return nil, false
	}
	values := []any{v}
	for _, step := range path[1:] {
		var next []any
		for _, v := range values {
			rv := plain(v)
			if !rv.IsValid() {
				continue
			}
			switch {
			case (step == "@items" || step == entries) && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array):
				for i := range rv.Len() {
					next = append(next, rv.Index(i).Interface())
				}
			case (step == "@values" || step == entries) && rv.Kind() == reflect.Map:
				for iter := rv.MapRange(); iter.Next(); {
					next = append(next, iter.Value().Interface())
				}
			case step == "@keys" && rv.Kind() == reflect.Map:
				for iter := rv.MapRange(); iter.Next(); {
					next = append(next, iter.Key().Interface())
				}
			case rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String:
				if field := rv.MapIndex(reflect.ValueOf(step).Convert(rv.Type().Key())); field.IsValid() {
					next = append(next, field.Interface())
				}
			case rv.Kind() == reflect.Struct:
				field, ok := celField(rv, step)
				if !ok {
					return nil, false
				}
				next = append(next, field.Interface())
			default:
				return nil, false
			}
		}
		values = next
	}
	return values, true
}

// plain returns v without pointers and interfaces, and a JSONObject as its
// map. It returns an invalid value for nil and null.
func plain(v any) reflect.Value {
	switch o := v.(type) {
	case nil, types.Null:
		return reflect.Value{}
	case JSONObject:
		v = o.values
	}
	rv := reflect.ValueOf(v)
	for rv.IsValid() && (rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return reflect.Value{}
		}
		rv = rv.Elem()
	}
	if rv.IsValid() && rv.Type() == jsonObjectType {
		return reflect.ValueOf(rv.Interface().(JSONObject).values)
	}
	return rv
}

// celField returns the field of a struct whose cel tag is name.
func celField(rv reflect.Value, name string) (reflect.Value, bool) {
	for i := range rv.NumField() {
		if rv.Type().Field(i).Tag.Get("cel") == name {
			return rv.Field(i), true
		}
	}
	return reflect.Value{}, false
}

// sizeOf is a value's size as CEL's size() reads it: characters of a string,
// bytes, or entries of a list or map. Other values have size 1.
func sizeOf(v any) uint64 {
	rv := plain(v)
	switch {
	case !rv.IsValid():
		return 0
	case rv.Kind() == reflect.String:
		return uint64(utf8.RuneCountInString(rv.String()))
	case rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array || rv.Kind() == reflect.Map:
		return uint64(rv.Len())
	}
	return 1
}

// formattedSize bounds the text format writes for a value with any clause.
// A string can be written as hex, two characters for each of up to four
// bytes of a character, and a list or map is written with its brackets,
// quotes and separators. It returns false for a value it can't bound.
func formattedSize(v any) (uint64, bool) {
	if val, ok := v.(ref.Val); ok {
		v = val.Value()
	}
	rv := plain(v)
	if !rv.IsValid() {
		return 4, true
	}
	switch rv.Kind() {
	case reflect.String:
		return addSizes(uint64(utf8.RuneCountInString(rv.String()))*8, 2), true
	case reflect.Bool:
		return 5, true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return formattedNumberSize, true
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return addSizes(uint64(rv.Len())*2, 2), true
		}
		total := uint64(2)
		for i := range rv.Len() {
			size, ok := formattedSize(rv.Index(i).Interface())
			if !ok {
				return 0, false
			}
			total = addSizes(total, addSizes(size, 2))
		}
		return total, true
	case reflect.Map:
		total := uint64(2)
		for iter := rv.MapRange(); iter.Next(); {
			key, ok := formattedSize(iter.Key().Interface())
			if !ok {
				return 0, false
			}
			value, ok := formattedSize(iter.Value().Interface())
			if !ok {
				return 0, false
			}
			total = addSizes(total, addSizes(addSizes(key, value), 4))
		}
		return total, true
	}
	return 0, false
}

func addSizes(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}
