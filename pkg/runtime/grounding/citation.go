package grounding

import (
	"fmt"
	"strings"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/tagparser"
)

type citation struct {
	textChunkID    string
	jsonPointer    string
	resourceHandle string
	toolCallID     string
	content        string

	validateText bool
}

func (c *citation) asTag() string {
	var sb strings.Builder
	sb.WriteString("<citation")
	if c.textChunkID != "" {
		sb.WriteString(" text_chunk=\"")
		sb.WriteString(c.textChunkID)
		sb.WriteString("\"")
	}
	if c.jsonPointer != "" {
		sb.WriteString(" json_pointer=\"")
		sb.WriteString(c.jsonPointer)
		sb.WriteString("\"")
	}
	if c.resourceHandle != "" {
		sb.WriteString(" resource=\"")
		sb.WriteString(c.resourceHandle)
		sb.WriteString("\"")
	}
	if c.toolCallID != "" {
		sb.WriteString(" tool_call_id=\"")
		sb.WriteString(c.toolCallID)
		sb.WriteString("\"")
	}
	sb.WriteString(">")
	sb.WriteString(c.content)
	sb.WriteString("</citation>")
	return sb.String()
}

func extractCitations(v serializable.Value, typ serializable.Type) ([]*citation, serializable.Value, error) {
	groundingConfigStack := stack[*serializable.GroundingConfiguration]{}
	typeStack := stack[serializable.Type]{}
	typeStack.Push(typ)

	citationCountStack := stack[*int]{}

	var citations []*citation
	var transformErr error

	var enc serializable.TransformEncoder
	enc = serializable.TransformEncoder{
		TransformString: func(s string) serializable.Value {
			if transformErr != nil {
				return serializable.VString(s)
			}

			groundingConfig := groundingConfigStack.Top()
			if groundingConfig == nil || !groundingConfig.Enabled {
				return serializable.VString(s)
			}

			var pendingCitation *citation

			p := tagparser.NewTagParser()

			var sb strings.Builder
			var tw *tagparser.TagWriter
			if !groundingConfig.PreserveCitations {
				tw = tagparser.NewTagWriter(&sb)
			}
			for evt, err := range p.Parse(strings.NewReader(s)) {
				if err != nil {
					transformErr = err
					return serializable.VString(s)
				}

				switch evt := evt.(type) {
				case tagparser.TagStart:
					if evt.Name == "citation" {
						pendingCitation = &citation{
							textChunkID:    evt.Attrs["text_chunk"],
							jsonPointer:    evt.Attrs["json_pointer"],
							resourceHandle: evt.Attrs["resource"],
							toolCallID:     evt.Attrs["tool_call_id"],
							validateText:   groundingConfig.ValidateText,
						}
					} else {
						if tw != nil {
							_, _ = tw.WriteContent(evt)
						}
					}
				case tagparser.TagEnd:
					if evt.Name == "citation" && evt.Raw != "" && pendingCitation != nil {
						citations = append(citations, pendingCitation)
						*citationCountStack.Top()++
						pendingCitation = nil
					} else {
						if tw != nil {
							_, _ = tw.WriteContent(evt)
						}
					}
				case tagparser.TextChunk:
					if pendingCitation != nil {
						pendingCitation.content += string(evt)
					}
					if tw != nil {
						_, _ = tw.WriteContent(evt)
					}
				default:
					if tw != nil {
						_, _ = tw.WriteContent(evt)
					}
				}
			}

			if tw != nil {
				s = sb.String()
			}

			return serializable.VString(s)
		},
		TransformList: func(v serializable.VList) serializable.Value {
			if transformErr != nil {
				return v
			}

			typ := typeStack.Top().(*serializable.TList)
			typeStack.Push(typ.Items)
			defer typeStack.Pop()

			elements := make([]serializable.Value, 0, v.LengthHint())

			for _, v := range v.Items(&transformErr) {
				elementEnc := enc
				if v != nil {
					v.Encode(&elementEnc)
					if transformErr != nil {
						break
					}
					elements = append(elements, elementEnc.Result)
				} else {
					elements = append(elements, nil)
				}
			}

			return serializable.NewList(elements...)
		},
		TransformMap: func(v serializable.VMap) serializable.Value {
			if transformErr != nil {
				return v
			}

			typ := typeStack.Top().(*serializable.TMap)

			var elements []serializable.ObjectProperty
			for key, value := range v.Items() {
				func() {
					propType := typ.Properties.Get(key)
					if propType == nil {
						// A property the type does not declare, which a map
						// that takes additional properties allows, asks for no
						// citations.
						elements = append(elements, serializable.ObjectProperty{Key: key, Value: value})
						return
					}
					typeStack.Push(propType.Type)
					defer typeStack.Pop()

					var citationCount int
					gc := propType.GroundingConfiguration
					if gc != nil {
						groundingConfigStack.Push(gc)
						defer groundingConfigStack.Pop()

						citationCountStack.Push(&citationCount)
						defer citationCountStack.Pop()
					}

					elementEnc := enc
					if value != nil {
						value.Encode(&elementEnc)
					}
					if gc != nil && gc.Enabled && citationCountStack.Top() != nil {
						if citationCount < gc.MinimumCitationCount {
							transformErr = fmt.Errorf("expected at least %d citations in field %s, got %d", gc.MinimumCitationCount, key, citationCount)
						}
					}

					elements = append(elements, serializable.ObjectProperty{
						Key:   key,
						Value: elementEnc.Result,
					})
				}()

				if transformErr != nil {
					break
				}
			}

			return serializable.NewMap(elements...)
		},
	}

	v.Encode(&enc)
	if transformErr != nil {
		return nil, nil, transformErr
	}

	return citations, enc.Result, nil
}

type stack[T any] []T

func (s *stack[T]) Push(t T) {
	*s = append(*s, t)
}
func (s *stack[T]) Pop() T {
	if len(*s) == 0 {
		var t T
		return t
	}
	t := (*s)[len(*s)-1]
	*s = (*s)[:len(*s)-1]
	return t
}
func (s *stack[T]) Top() T {
	if len(*s) == 0 {
		var t T
		return t
	}
	return (*s)[len(*s)-1]
}
