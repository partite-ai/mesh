package common

import (
	"fmt"
	"regexp"
	"unicode/utf8"
)

const (
	maxTagNameBytes  = 255
	maxTagValueBytes = 4 * 1024
	maxTagsPerSet    = 32
)

var tagKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9_\-.\[\]/]+$`)

type Tag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// CheckTags checks the tags a caller gives a new conversation or request. The
// error says what is wrong with them, without naming where they came from.
func CheckTags(tags []*Tag) error {
	if len(tags) > maxTagsPerSet {
		return fmt.Errorf("must have at most %d tags", maxTagsPerSet)
	}
	for i, tag := range tags {
		if tag == nil {
			return fmt.Errorf("tag %d must not be null", i)
		}
		if len(tag.Name) == 0 || len(tag.Name) > maxTagNameBytes {
			return fmt.Errorf("tag key %q must be 1 to %d bytes", tag.Name, maxTagNameBytes)
		}
		if !tagKeyPattern.MatchString(tag.Name) {
			return fmt.Errorf("tag key %q must consist only of alphanumeric character, or the following special characters: _-./[]", tag.Name)
		}
		if len(tag.Value) > maxTagValueBytes {
			return fmt.Errorf("tag %q must have a value of at most %d bytes", tag.Name, maxTagValueBytes)
		}
		if !utf8.ValidString(tag.Value) {
			return fmt.Errorf("tag %q must have a UTF-8 value", tag.Name)
		}
	}
	return nil
}
