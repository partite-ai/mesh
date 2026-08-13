package tagparser

import (
	"bufio"
	"bytes"
	"io"
	"iter"
	"unicode"
)

const textChunkSize = 100

type TagParser struct{}

func NewTagParser() *TagParser {
	return &TagParser{}
}

func (p *TagParser) Parse(reader io.Reader) iter.Seq2[ContentChunk, error] {
	var tagStack []string

	capReader := newCaptureReader(bufio.NewReaderSize(reader, 128))

	skipWhitespace := func() (rune, error) {
		for {
			r, err := capReader.readRune()
			if err != nil {
				return 0, err
			}

			if !unicode.IsSpace(r) {
				return r, nil
			}
		}
	}

	readAttribute := func() (string, string, bool, error) {
		var buf bytes.Buffer

		r, err := skipWhitespace()
		if err != nil {
			return "", "", false, err
		}

		if !isNameStart(r) {
			capReader.unreadRune()
			return "", "", false, nil
		}

		buf.WriteRune(r)
		for {
			r, err := capReader.readRune()
			if err != nil {
				return "", "", false, err
			}

			if !isNameElement(r) {
				capReader.unreadRune()
				break
			}

			buf.WriteRune(r)
		}

		attrName := buf.String()
		buf.Reset()

		r, err = skipWhitespace()
		if err != nil {
			return "", "", false, err
		}

		if r != '=' {
			return "", "", false, nil
		}

		r, err = skipWhitespace()
		if err != nil {
			return "", "", false, err
		}

		if r != '"' {
			return "", "", false, nil
		}

		for {
			r, err := capReader.readRune()
			if err != nil {
				return "", "", false, err
			}

			switch r {
			case eof:
				return "", "", false, nil
			case '"':
				return attrName, buf.String(), true, nil
			default:
				buf.WriteRune(r)
			}
		}
	}

	readText := func() (TextChunk, error) {
		defer capReader.resetCapture()
		for {
			r, err := capReader.readRune()
			if err != nil {
				return capReader.capture(), err
			}

			switch r {
			case eof:
				return capReader.capture(), nil
			case '<':
				capReader.unreadRune()
				return capReader.capture(), nil
			default:
				if capReader.captureLen() >= textChunkSize {
					return capReader.capture(), nil
				}
			}
		}
	}

	readEndTag := func() (ContentChunk, error) {
		defer capReader.resetCapture()

		maxRead := 0
		for _, t := range tagStack {
			if len(t) > maxRead {
				maxRead = len(t)
			}
		}

		for i := 0; i < maxRead+1; i++ {
			r, err := capReader.readRune()
			if err != nil {
				return nil, err
			}

			switch r {
			case eof:
				return capReader.capture(), nil
			case '>':
				for i := len(tagStack) - 1; i >= 0; i-- {
					if "</"+tagStack[i]+">" == string(capReader.capture()) {
						return TagEnd{Name: tagStack[i], Raw: string(capReader.capture())}, nil
					}
				}
				return capReader.capture(), nil
			}
		}

		return capReader.capture(), nil
	}

	readStartTag := func() ([]ContentChunk, error) {
		defer capReader.resetCapture()

		// read the tag name
		var tagName string
		r, err := capReader.readRune()
		if err != nil {
			return nil, err
		}
		valid := isNameStart(r)
		if !valid {
			return []ContentChunk{capReader.capture()}, nil
		}

		for {
			r, err := capReader.readRune()
			if err != nil {
				return nil, err
			}

			valid = isNameElement(r)

			if !valid {
				capReader.unreadRune()
				tagName = string(capReader.capture())[1:]
				break
			}
		}

		attrs := make(map[string]string)

	readAttrs:
		for {
			r, err = skipWhitespace()
			if err != nil {
				return nil, err
			}
			switch r {
			case eof:
				return []ContentChunk{capReader.capture()}, nil
			case '>', '/':
				break readAttrs
			default:
				capReader.unreadRune()
				attrName, attrValue, ok, err := readAttribute()
				if err != nil {
					return nil, err
				}

				if !ok {
					return []ContentChunk{capReader.capture()}, nil
				}

				attrs[attrName] = attrValue
			}
		}

		switch r {
		case '>':
			return []ContentChunk{TagStart{Name: tagName, Attrs: attrs, Raw: string(capReader.capture())}}, nil
		case '/':
			r, err := capReader.readRune()
			if err != nil {
				return nil, err
			}

			if r == '>' {
				return []ContentChunk{TagStart{Name: tagName, Attrs: attrs, Raw: string(capReader.capture())}, TagEnd{Name: tagName}}, nil
			}
		}

		return []ContentChunk{capReader.capture()}, nil
	}

	return func(yield func(ContentChunk, error) bool) {
		for {
			// read the next character to decide what to do
			r, err := capReader.readRune()
			if err != nil {
				yield(nil, err)
				return
			}

			switch r {
			case eof:
				// If we've reached the end of the file, yield the last text chunk and return
				if capReader.captureLen() > 0 {
					if !yield(capReader.capture(), nil) {
						return
					}
				}

				for i := len(tagStack) - 1; i >= 0; i-- {
					if !yield(TagEnd{Name: tagStack[i]}, nil) {
						return
					}
				}

				return
			case '<':
				// peek at the next character to determine if this is a start or end tag
				r, err := capReader.readRune()
				if err != nil {
					yield(nil, err)
					return
				}

				if r == '/' {
					// this is an end tag
					maybeEndTag, err := readEndTag()
					if err != nil {
						yield(nil, err)
						return
					}

					// pop all tags until the end tag is found
					if te, ok := maybeEndTag.(TagEnd); ok {
						for i := len(tagStack) - 1; i >= 0; i-- {
							if tagStack[i] == te.Name {
								tagStack = tagStack[:i]
								break
							} else {
								if !yield(TagEnd{Name: tagStack[i]}, nil) {
									return
								}
							}
						}
					}

					if !yield(maybeEndTag, nil) {
						return
					}
				} else {
					capReader.unreadRune()
					tags, err := readStartTag()
					if err != nil {
						yield(nil, err)
						return
					}

					for _, tag := range tags {
						switch t := tag.(type) {
						case TagStart:
							tagStack = append(tagStack, t.Name)
						case TagEnd:
							tagStack = tagStack[:len(tagStack)-1]
						}

						if !yield(tag, nil) {
							return
						}
					}
				}
			default:
				txt, err := readText()
				if err != nil {
					yield(nil, err)
					return
				}

				if !yield(txt, nil) {
					return
				}

			}
		}
	}
}

func isNameStart(r rune) bool {
	switch r {
	case ':', '_':
		return true
	default:
		if r >= 'A' && r <= 'Z' {
			return true
		} else if r >= 'a' && r <= 'z' {
			return true
		} else if r >= 0xC0 && r <= 0xD6 {
			return true
		} else if r >= 0xD8 && r <= 0xF6 {
			return true
		} else if r >= 0xF8 && r <= 0x2FF {
			return true
		} else if r >= 0x370 && r <= 0x37D {
			return true
		} else if r >= 0x37F && r <= 0x1FFF {
			return true
		} else if r >= 0x200C && r <= 0x200D {
			return true
		} else if r >= 0x2070 && r <= 0x218F {
			return true
		} else if r >= 0x2C00 && r <= 0x2FEF {
			return true
		} else if r >= 0x3001 && r <= 0xD7FF {
			return true
		} else if r >= 0xF900 && r <= 0xFDCF {
			return true
		} else if r >= 0xFDF0 && r <= 0xFFFD {
			return true
		} else if r >= 0x10000 && r <= 0xEFFFF {
			return true
		}
		return false
	}
}

func isNameElement(r rune) bool {
	if isNameStart(r) {
		return true
	}

	switch r {
	case '-', '.', 0xB7:
		return true
	default:
		if r >= '0' && r <= '9' {
			return true
		} else if r >= 0x0300 && r <= 0x036F {
			return true
		} else if r >= 0x203F && r <= 0x2040 {
			return true
		}
		return false
	}
}
