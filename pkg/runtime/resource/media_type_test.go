package resource

import "testing"

func TestMatchMediaType(t *testing.T) {
	cases := []struct {
		declared, actual string
		want             bool
	}{
		{"text/vnd.example.person", "text/vnd.example.person", true},
		{"text/vnd.example.person", "TEXT/Vnd.Example.Person; charset=utf-8", true},
		{"text/vnd.example.person", "text/plain", false},
		{"image/*", "image/png", true},
		{"image/*", "application/pdf", false},
		{"*/*", "application/vnd.example.session", true},
		{"application/vnd.example.person+json", "application/vnd.example.person+json", true},
		{"application/vnd.example.person+json", "application/json", false},
		{"not a type", "text/plain", false},
		{"text/plain", "", false},
	}
	for _, c := range cases {
		if got := MatchMediaType(c.declared, c.actual); got != c.want {
			t.Errorf("MatchMediaType(%q, %q) = %v; want %v", c.declared, c.actual, got, c.want)
		}
	}
}

func TestNormalizeMediaTypeRefusesWhatIsNotOne(t *testing.T) {
	for _, mediaType := range []string{"", "text", "text/", "*/plain", "a b/c"} {
		if _, err := NormalizeMediaType(mediaType); err == nil {
			t.Errorf("NormalizeMediaType(%q) accepted it", mediaType)
		}
	}
}
