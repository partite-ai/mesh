package tagheader

import (
	"net/http"
	"strings"
	"testing"
)

// headerLines builds a header that holds each value on a line of its own.
func headerLines(name string, values ...string) http.Header {
	h := http.Header{}
	for _, v := range values {
		h.Add(name, v)
	}
	return h
}

func TestParse(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		got, err := Parse(http.Header{}, "Partite-Conversation-Tags")
		if err != nil || got != nil {
			t.Fatalf("got %v, %v; want nil, nil", got, err)
		}
	})

	valid := map[string]struct {
		lines []string
		want  [][2]string
	}{
		"one tag per line, in order": {
			lines: []string{"team=platform", "slack.channel=C0123", "note=café"},
			want:  [][2]string{{"team", "platform"}, {"slack.channel", "C0123"}, {"note", "café"}},
		},
		"comma-separated on one line": {
			lines: []string{"team=platform,source=slack"},
			want:  [][2]string{{"team", "platform"}, {"source", "slack"}},
		},
		"lines merged by a proxy": {
			lines: []string{"team=platform, source=slack"},
			want:  [][2]string{{"team", "platform"}, {"source", "slack"}},
		},
		"lines and commas together, in order": {
			lines: []string{"a=1,b=2", "c=3"},
			want:  [][2]string{{"a", "1"}, {"b", "2"}, {"c", "3"}},
		},
		"duplicate keys are kept": {
			lines: []string{"env=staging,env=prod"},
			want:  [][2]string{{"env", "staging"}, {"env", "prod"}},
		},
		"percent-encoded comma": {
			lines: []string{"range=1%2C2"},
			want:  [][2]string{{"range", "1,2"}},
		},
		"percent-encoded non-ASCII": {
			lines: []string{"note=caf%C3%A9"},
			want:  [][2]string{{"note", "café"}},
		},
		"percent-encoded space at the end": {
			lines: []string{"note=a%20"},
			want:  [][2]string{{"note", "a "}},
		},
		"item encoded whole, as a generated client sends it": {
			lines: []string{"team%3Dplatform,range%3D1%252C2"},
			want:  [][2]string{{"team", "platform"}, {"range", "1%2C2"}},
		},
		"plus stays a plus": {
			lines: []string{"q=a+b"},
			want:  [][2]string{{"q", "a+b"}},
		},
		"value keeps a later equals sign": {
			lines: []string{"query=a=b"},
			want:  [][2]string{{"query", "a=b"}},
		},
		"empty value is allowed": {
			lines: []string{"a="},
			want:  [][2]string{{"a", ""}},
		},
		"value of exactly 4 KiB": {
			lines: []string{"a=" + strings.Repeat("x", 4*1024)},
			want:  [][2]string{{"a", strings.Repeat("x", 4*1024)}},
		},
	}
	for name, tc := range valid {
		t.Run(name, func(t *testing.T) {
			got, err := Parse(headerLines("Partite-Conversation-Tags", tc.lines...), "Partite-Conversation-Tags")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d tags, want %d", len(got), len(tc.want))
			}
			for i, w := range tc.want {
				if got[i].Name != w[0] || got[i].Value != w[1] {
					t.Fatalf("tag %d = %+v, want %v", i, got[i], w)
				}
			}
		})
	}

	var many []string
	for i := 0; i < 33; i++ {
		many = append(many, "k"+strings.Repeat("a", i)+"=v")
	}
	invalid := map[string][]string{
		"empty":                   {""},
		"empty key":               {"=x"},
		"trailing comma":          {"a=1,"},
		"key over 255":            {strings.Repeat("n", 256) + "=x"},
		"key with a space":        {"Slack Channel=x"},
		"key with a pipe":         {"a|b=x"},
		"33 tags on 33 lines":     many,
		"33 tags on one line":     {strings.Join(many, ",")},
		"value over 4 KiB":        {"a=" + strings.Repeat("x", 4*1024+1)},
		"over 8 KiB":              {"a=" + strings.Repeat("x", 4*1024), "b=" + strings.Repeat("x", 4*1024)},
		"raw percent sign":        {"discount=50%"},
		"value that is not UTF-8": {"a=%FF"},
	}
	for name, lines := range invalid {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(headerLines("Partite-Request-Tags", lines...), "Partite-Request-Tags"); err == nil {
				t.Fatalf("expected an error for %q", lines)
			}
		})
	}
}
