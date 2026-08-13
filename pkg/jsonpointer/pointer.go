package jsonpointer

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/partite-ai/mesh/pkg/serializable"
)

var (
	ErrInvalidPointer = errors.New("invalid JSON pointer")
	ErrNotFound       = errors.New("value not found")
)

var escapeSequenceRegex = regexp.MustCompile(`~.`)

// Pointer represents a parsed JSON pointer
type Pointer struct {
	segments []string
}

// Parse creates a new Pointer from a string representation
func Parse(ptr string) (*Pointer, error) {
	if ptr == "" {
		return &Pointer{segments: []string{}}, nil
	}
	if !strings.HasPrefix(ptr, "/") {
		return nil, ErrInvalidPointer
	}

	segments := strings.Split(ptr[1:], "/")
	for i := range segments {
		s, err := unescapeSegment(segments[i])
		if err != nil {
			return nil, err
		}
		segments[i] = s
	}
	return &Pointer{segments: segments}, nil
}

// Eval evaluates the pointer against a value and returns the referenced value
func (p *Pointer) Eval(value serializable.Value) (serializable.Value, error) {
	current := value
	for _, segment := range p.segments {
		switch v := current.(type) {
		case serializable.VMap:
			var ok bool
			current, ok = v.Get(segment)
			if !ok {
				return nil, ErrNotFound
			}
		case serializable.IndexableList:
			idx, err := strconv.Atoi(segment)
			if err != nil {
				return nil, ErrInvalidPointer
			}

			if idx < 0 || idx >= v.Size() {
				return nil, ErrNotFound
			}

			current = v.Get(idx)
		case serializable.VList:
			idx, err := strconv.Atoi(segment)
			if err != nil {
				return nil, ErrInvalidPointer
			}

			matched := false
			for i, item := range v.Items(&err) {
				if i == idx {
					current = item
					matched = true
					break
				}
			}

			if err != nil {
				return nil, err
			}

			if !matched {
				return nil, ErrNotFound
			}
		// case serializable.VReference:
		// TODO: should we support this specially for data
		// types? If so, how should we handle it?
		default:
			return nil, ErrNotFound
		}
	}
	return current, nil
}

func unescapeSegment(segment string) (string, error) {
	matches := escapeSequenceRegex.FindAllStringIndex(segment, -1)
	if matches == nil {
		return segment, nil
	}

	var sb strings.Builder
	lastPos := 0

	for _, match := range matches {
		// Append the part before this escape sequence
		sb.WriteString(segment[lastPos:match[0]])

		// Get the character after the tilde
		if match[1]-match[0] != 2 {
			return "", ErrInvalidPointer
		}
		escapeChar := segment[match[0]+1]

		// Replace with appropriate character
		switch escapeChar {
		case '0':
			sb.WriteByte('~')
		case '1':
			sb.WriteByte('/')
		default:
			return "", ErrInvalidPointer
		}

		lastPos = match[1]
	}

	// Append any remaining part after the last match
	sb.WriteString(segment[lastPos:])
	return sb.String(), nil
}

func escapeSegment(segment string) string {
	segment = strings.ReplaceAll(segment, "~", "~0")
	segment = strings.ReplaceAll(segment, "/", "~1")
	return segment
}

// String returns the string representation of the pointer
func (p *Pointer) String() string {
	if len(p.segments) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, segment := range p.segments {
		sb.WriteString("/")
		sb.WriteString(escapeSegment(segment))
	}
	return sb.String()
}
