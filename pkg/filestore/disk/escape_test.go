package disk

import "testing"

func TestEscapePathSegment(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"uploads", "uploads"},
		{"01HXYZ123", "01HXYZ123"},
		{"a.b-c_d", "a.b-c_d"},
		{"weird/name", "weird%2Fname"},
		{"..", "%2E."},
		{".git", "%2Egit"},
		{"foo bar", "foo%20bar"},
		{"", ""},
		{"%", "%25"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			if got := escapePathSegment(tc.in); got != tc.want {
				t.Fatalf("escapePathSegment(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
