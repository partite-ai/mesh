package common

import (
	"strings"
	"testing"
)

func TestCheckTags(t *testing.T) {
	var most []*Tag
	for range maxTagsPerSet {
		most = append(most, &Tag{Name: "k", Value: "v"})
	}
	valid := map[string][]*Tag{
		"none":                {},
		"32 tags":             most,
		"key of 255 bytes":    {{Name: strings.Repeat("n", 255)}},
		"key with every mark": {{Name: "a_b-c.d[e]/f"}},
		"value of 4 KiB":      {{Name: "a", Value: strings.Repeat("x", 4*1024)}},
	}
	for name, tags := range valid {
		if err := CheckTags(tags); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	invalid := map[string][]*Tag{
		"33 tags":                 append(most, &Tag{Name: "k"}),
		"null tag":                {nil},
		"empty key":               {{Value: "x"}},
		"key over 255":            {{Name: strings.Repeat("n", 256)}},
		"key with a space":        {{Name: "Slack Channel"}},
		"value over 4 KiB":        {{Name: "a", Value: strings.Repeat("x", 4*1024+1)}},
		"value that is not UTF-8": {{Name: "a", Value: "\xff"}},
	}
	for name, tags := range invalid {
		if err := CheckTags(tags); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
