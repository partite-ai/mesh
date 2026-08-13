package jsonpointer

import (
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/stretchr/testify/assert"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []string
		wantErr bool
	}{
		{"empty", "", []string{}, false},
		{"root", "/", []string{""}, false},
		{"simple", "/foo", []string{"foo"}, false},
		{"nested", "/foo/bar", []string{"foo", "bar"}, false},
		{"with_numbers", "/foo/123", []string{"foo", "123"}, false},
		{"escaped_slash", "/foo/~1bar", []string{"foo", "/bar"}, false},
		{"escaped_tilde", "/foo/~0bar", []string{"foo", "~bar"}, false},
		{"invalid_no_slash", "foo", nil, true},
		{"invalid_escape", "/foo/~2bar", nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got.segments)
		})
	}
}

func TestEval(t *testing.T) {
	testMap := serializable.NewMap(
		serializable.ObjectProperty{Key: "foo", Value: serializable.VString("bar")},
		serializable.ObjectProperty{Key: "nested", Value: serializable.NewMap(
			serializable.ObjectProperty{Key: "baz", Value: serializable.VString("qux")},
		)},
		serializable.ObjectProperty{Key: "arr", Value: serializable.NewList[serializable.Value](
			serializable.VString("first"),
			serializable.VString("second"),
		)},
		serializable.ObjectProperty{Key: "arr2", Value: nonIndexList{serializable.NewList[serializable.Value](
			serializable.VString("first"),
			serializable.VString("second"),
		)}},
	)

	tests := []struct {
		name    string
		ptr     string
		want    serializable.Value
		wantErr bool
	}{
		{"simple", "/foo", serializable.VString("bar"), false},
		{"nested", "/nested/baz", serializable.VString("qux"), false},
		{"array", "/arr/1", serializable.VString("second"), false},
		{"array", "/arr2/1", serializable.VString("second"), false},
		{"not_found", "/missing", nil, true},
		{"invalid_index", "/arr/invalid", nil, true},
		{"invalid_index", "/arr2/invalid", nil, true},
		{"out_of_bounds", "/arr/2", nil, true},
		{"out_of_bounds", "/arr2/2", nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ptr, err := Parse(tt.ptr)
			assert.NoError(t, err)

			got, err := ptr.Eval(testMap)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestString(t *testing.T) {
	tests := []struct {
		name     string
		segments []string
		want     string
	}{
		{"empty", []string{}, ""},
		{"simple", []string{"foo"}, "/foo"},
		{"nested", []string{"foo", "bar"}, "/foo/bar"},
		{"escaped", []string{"foo", "/bar", "~tilde"}, "/foo/~1bar/~0tilde"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &Pointer{segments: tt.segments}
			assert.Equal(t, tt.want, p.String())
		})
	}
}

type nonIndexList struct {
	serializable.VList
}
