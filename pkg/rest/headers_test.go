package rest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/partite-ai/optional"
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
	got, herr := tagsHeader(headerWith(headerConversationTags, "team=platform"), headerConversationTags)
	if herr != nil || len(got) != 1 || got[0].Name != "team" || got[0].Value != "platform" {
		t.Fatalf("got %v, %v; want one tag team=platform", got, herr)
	}

	_, herr = tagsHeader(headerWith(headerRequestTags, "=x"), headerRequestTags)
	if herr == nil {
		t.Fatal("expected an error for an empty key")
	}
	if herr.Header != headerRequestTags {
		t.Fatalf("error header = %q, want %q", herr.Header, headerRequestTags)
	}
}

func TestTracingHeader(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		got, herr := tracingHeader(http.Header{})
		if herr != nil || got.HasValue() {
			t.Fatalf("got %v, %v; want no value, nil", got, herr)
		}
	})

	for raw, want := range map[string]optional.Optional[bool]{"true": optional.Of(true), "false": optional.Of(false)} {
		t.Run(raw, func(t *testing.T) {
			got, herr := tracingHeader(headerWith(headerConversationTracing, raw))
			if herr != nil || got != want {
				t.Fatalf("got %v, %v; want %v, nil", got, herr, want)
			}
		})
	}

	for _, raw := range []string{"", "0", "False", "off"} {
		t.Run("invalid "+raw, func(t *testing.T) {
			_, herr := tracingHeader(headerWith(headerConversationTracing, raw))
			if herr == nil {
				t.Fatalf("expected an error for %q", raw)
			}
			if herr.Header != headerConversationTracing {
				t.Fatalf("error header = %q, want %q", herr.Header, headerConversationTracing)
			}
		})
	}

	t.Run("two header lines", func(t *testing.T) {
		h := http.Header{}
		h.Add(headerConversationTracing, "true")
		h.Add(headerConversationTracing, "false")
		if _, herr := tracingHeader(h); herr == nil {
			t.Fatal("expected an error for two header lines")
		}
	})
}
