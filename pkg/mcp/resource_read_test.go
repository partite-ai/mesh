package mcp

import "testing"

func TestTextPart(t *testing.T) {
	tests := []struct {
		offset, limit int
		want          string
	}{
		{0, 0, "héllo wörld"},
		{6, 0, "wörld"},
		{1, 4, "éllo"},
		{6, 100, "wörld"},
		{100, 5, ""},
		{-3, 2, "hé"},
	}
	for _, test := range tests {
		if got := textPart("héllo wörld", test.offset, test.limit); got != test.want {
			t.Errorf("textPart(offset %d, limit %d) = %q, want %q", test.offset, test.limit, got, test.want)
		}
	}
}
