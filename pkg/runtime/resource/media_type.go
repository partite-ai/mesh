// Package resource holds what the runtime knows about MCP resources: the
// resources that enter a conversation, and the tools that take them.
package resource

import (
	"fmt"
	"mime"
	"strings"
)

// NormalizeMediaType returns a media type as type/subtype in lower case, with
// any parameters, such as charset, dropped. A declared media type may use a
// wildcard, as image/* or */*.
func NormalizeMediaType(mediaType string) (string, error) {
	parsed, _, err := mime.ParseMediaType(mediaType)
	if err != nil {
		return "", fmt.Errorf("invalid media type %q: %w", mediaType, err)
	}
	kind, subtype, ok := strings.Cut(parsed, "/")
	if !ok || kind == "" || subtype == "" {
		return "", fmt.Errorf("invalid media type %q: want type/subtype", mediaType)
	}
	if kind == "*" && subtype != "*" {
		return "", fmt.Errorf("invalid media type %q: only */* may have a wildcard type", mediaType)
	}
	return parsed, nil
}

// MatchMediaType reports whether a resource's media type is one a tool
// parameter takes. Both are compared as type/subtype, without case and without
// parameters. A declared image/* takes any image, and */* any resource.
func MatchMediaType(declared, actual string) bool {
	declared, err := NormalizeMediaType(declared)
	if err != nil {
		return false
	}
	actual, err = NormalizeMediaType(actual)
	if err != nil {
		return false
	}
	if declared == "*/*" || declared == actual {
		return true
	}
	declaredKind, declaredSubtype, _ := strings.Cut(declared, "/")
	actualKind, _, _ := strings.Cut(actual, "/")
	return declaredSubtype == "*" && declaredKind == actualKind
}
