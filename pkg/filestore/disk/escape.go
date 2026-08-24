package disk

import "strings"

// escapePathSegment maps an arbitrary string to a filesystem-safe path
// segment. Bytes outside [A-Za-z0-9._-] are percent-encoded; a leading
// '.' is always encoded so reserved names like ".." or ".git" don't
// appear on disk as dotfiles. The escape character '%' is itself
// escaped to keep the encoding reversible.
func escapePathSegment(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if needsEscape(c, i) {
			b.WriteByte('%')
			b.WriteByte(hexDigit(c >> 4))
			b.WriteByte(hexDigit(c & 0x0F))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func needsEscape(c byte, pos int) bool {
	if pos == 0 && c == '.' {
		return true
	}
	return !isPathSafeByte(c)
}

func isPathSafeByte(c byte) bool {
	switch {
	case c >= 'A' && c <= 'Z':
		return true
	case c >= 'a' && c <= 'z':
		return true
	case c >= '0' && c <= '9':
		return true
	case c == '.' || c == '_' || c == '-':
		return true
	}
	return false
}

func hexDigit(n byte) byte {
	if n < 10 {
		return '0' + n
	}
	return 'A' + (n - 10)
}
