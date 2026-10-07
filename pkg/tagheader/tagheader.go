// Package tagheader reads the HTTP headers that carry the tags of a new
// conversation or request.
package tagheader

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/partite-ai/mesh/pkg/datastore/common"
)

const (
	maxHeaderBytes   = 8 * 1024
	maxTagNameBytes  = 255
	maxTagValueBytes = 4 * 1024
	maxTagsPerSet    = 32
)

var tagKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9_\-.\[\]/]+$`)

// Parse reads a tags header: comma-separated key=value tags, on one header line or several.
// It returns nil when the header is absent and the tags in header order otherwise.
//
// Each tag is percent-decoded before it is split on its first "=". A client writing the header
// by hand sends plain values as they are and encodes only ",", "%", non-ASCII characters, and
// spaces at either end. A client generated from an OpenAPI spec that declares the header as an
// array of strings encodes each item whole, "=" included, and decodes to the same tag.
//
// The error says what is wrong with the header, without its name.
func Parse(h http.Header, name string) ([]*common.Tag, error) {
	values := h.Values(name)
	if len(values) == 0 {
		return nil, nil
	}
	headerBytes := 0
	for _, line := range values {
		headerBytes += len(line)
	}
	if headerBytes > maxHeaderBytes {
		return nil, fmt.Errorf("must be at most %d bytes", maxHeaderBytes)
	}

	var tags []*common.Tag
	for _, line := range values {
		for item := range strings.SplitSeq(line, ",") {
			if len(tags) == maxTagsPerSet {
				return nil, fmt.Errorf("must have at most %d tags", maxTagsPerSet)
			}
			tagKV, err := url.PathUnescape(strings.TrimSpace(item))
			if err != nil {
				return nil, fmt.Errorf("tag %q is not valid percent-encoding", item)
			}
			k, v, _ := strings.Cut(tagKV, "=")
			if len(k) == 0 || len(k) > maxTagNameBytes {
				return nil, fmt.Errorf("tag key %q must be 1 to %d bytes", k, maxTagNameBytes)
			}
			if !tagKeyPattern.MatchString(k) {
				return nil, fmt.Errorf("tag key %q must consist only of alphanumeric character, or the following special characters: _-./[]", k)
			}
			if len(v) > maxTagValueBytes {
				return nil, fmt.Errorf("tag %q must have a value of at most %d bytes", k, maxTagValueBytes)
			}
			if !utf8.ValidString(v) {
				return nil, fmt.Errorf("tag %q must have a UTF-8 value", k)
			}
			tags = append(tags, &common.Tag{Name: k, Value: v})
		}
	}
	return tags, nil
}
