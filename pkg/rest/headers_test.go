package rest

import (
	"net/http"
	"strings"
	"testing"
)

func headerWith(name, value string) http.Header {
	h := http.Header{}
	h.Set(name, value)
	return h
}

func TestExternalIDHeader(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		got, herr := externalIDHeader(http.Header{})
		if herr != nil || got.HasValue() {
			t.Fatalf("got %v, %v; want no value, nil", got, herr)
		}
	})

	for _, raw := range []string{"slack:T1:C1:1.000", strings.Repeat("x", 255)} {
		t.Run("valid "+raw[:8], func(t *testing.T) {
			got, herr := externalIDHeader(headerWith(headerConversationExternalID, raw))
			if herr != nil {
				t.Fatalf("unexpected error: %v", herr)
			}
			if got.Value() != raw {
				t.Fatalf("got %q, want %q", got.Value(), raw)
			}
		})
	}

	invalid := map[string]string{
		"empty":        ``,
		"256 bytes":    strings.Repeat("x", 256),
		"invalid utf8": "\xff",
	}
	for name, raw := range invalid {
		t.Run(name, func(t *testing.T) {
			_, herr := externalIDHeader(headerWith(headerConversationExternalID, raw))
			if herr == nil {
				t.Fatalf("expected an error for %q", raw)
			}
			if herr.Header != headerConversationExternalID {
				t.Fatalf("error header = %q, want %q", herr.Header, headerConversationExternalID)
			}
		})
	}

	t.Run("two header lines", func(t *testing.T) {
		h := http.Header{}
		h.Add(headerConversationExternalID, "a")
		h.Add(headerConversationExternalID, "b")
		if _, herr := externalIDHeader(h); herr == nil {
			t.Fatal("expected an error for two header lines")
		}
	})
}

func TestTagsHeader(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		got, herr := tagsHeader(http.Header{}, headerConversationTags)
		if herr != nil || got != nil {
			t.Fatalf("got %v, %v; want nil, nil", got, herr)
		}
	})

	t.Run("array in order", func(t *testing.T) {
		got, herr := tagsHeader(headerWith(headerConversationTags, `[{"name":"team","value":"platform"},{"name":"Slack Channel","value":"C0123"},{"name":"note","value":"café"}]`), headerConversationTags)
		if herr != nil {
			t.Fatalf("unexpected error: %v", herr)
		}
		want := [][2]string{{"team", "platform"}, {"Slack Channel", "C0123"}, {"note", "café"}}
		if len(got) != len(want) {
			t.Fatalf("got %d tags, want %d", len(got), len(want))
		}
		for i, w := range want {
			if got[i].Name != w[0] || got[i].Value != w[1] {
				t.Fatalf("tag %d = %+v, want %v", i, got[i], w)
			}
		}
	})

	t.Run("empty array", func(t *testing.T) {
		got, herr := tagsHeader(headerWith(headerConversationTags, `[]`), headerConversationTags)
		if herr != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %v, %v; want empty non-nil slice, nil", got, herr)
		}
	})

	t.Run("empty value is allowed", func(t *testing.T) {
		got, herr := tagsHeader(headerWith(headerConversationTags, `[{"name":"a","value":""}]`), headerConversationTags)
		if herr != nil || len(got) != 1 || got[0].Value != "" {
			t.Fatalf("got %v, %v; want one tag a=\"\"", got, herr)
		}
	})

	t.Run("value of exactly 4 KiB", func(t *testing.T) {
		got, herr := tagsHeader(headerWith(headerRequestTags, `[{"name":"a","value":"`+strings.Repeat("x", 4*1024)+`"}]`), headerRequestTags)
		if herr != nil || len(got) != 1 {
			t.Fatalf("got %v, %v; want one tag", got, herr)
		}
	})

	var many []string
	for i := 0; i < 33; i++ {
		many = append(many, `{"name":"k`+strings.Repeat("a", i)+`","value":"v"}`)
	}
	invalid := map[string]string{
		"empty":            ``,
		"malformed":        `[`,
		"object":           `{"name":"a","value":"b"}`,
		"string element":   `["a"]`,
		"null element":     `[null]`,
		"integer value":    `[{"name":"a","value":1}]`,
		"missing name":     `[{"value":"x"}]`,
		"empty name":       `[{"name":"","value":"x"}]`,
		"name over 255":    `[{"name":"` + strings.Repeat("n", 256) + `","value":"x"}]`,
		"33 tags":          `[` + strings.Join(many, ",") + `]`,
		"value over 4 KiB": `[{"name":"a","value":"` + strings.Repeat("x", 4*1024+1) + `"}]`,
		"over 8 KiB":       `[{"name":"a","value":"` + strings.Repeat("x", 8*1024) + `"}]`,
	}
	for name, raw := range invalid {
		t.Run(name, func(t *testing.T) {
			_, herr := tagsHeader(headerWith(headerRequestTags, raw), headerRequestTags)
			if herr == nil {
				t.Fatalf("expected an error for %q", raw)
			}
			if herr.Header != headerRequestTags {
				t.Fatalf("error header = %q, want %q", herr.Header, headerRequestTags)
			}
		})
	}

	t.Run("two header lines", func(t *testing.T) {
		h := http.Header{}
		h.Add(headerRequestTags, `[{"name":"a","value":"1"}]`)
		h.Add(headerRequestTags, `[{"name":"b","value":"2"}]`)
		if _, herr := tagsHeader(h, headerRequestTags); herr == nil {
			t.Fatal("expected an error for two header lines")
		}
	})
}
