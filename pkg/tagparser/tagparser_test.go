package tagparser

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTagParser_Parse(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []ContentChunk
	}{
		{
			name:  "simple tag",
			input: "<div>hello</div>",
			expected: []ContentChunk{
				TagStart{Name: "div", Attrs: map[string]string{}, Raw: "<div>"},
				TextChunk("hello"),
				TagEnd{Name: "div", Raw: "</div>"},
			},
		},
		{
			name:  "self-closing tag",
			input: "<br/>",
			expected: []ContentChunk{
				TagStart{Name: "br", Attrs: map[string]string{}, Raw: "<br/>"},
				TagEnd{Name: "br"},
			},
		},
		{
			name:  "nested tags",
			input: "<div><span>text</span></div>",
			expected: []ContentChunk{
				TagStart{Name: "div", Attrs: map[string]string{}, Raw: "<div>"},
				TagStart{Name: "span", Attrs: map[string]string{}, Raw: "<span>"},
				TextChunk("text"),
				TagEnd{Name: "span", Raw: "</span>"},
				TagEnd{Name: "div", Raw: "</div>"},
			},
		},
		{
			name:  "tag with attributes",
			input: `<div class="main" id="content">text</div>`,
			expected: []ContentChunk{
				TagStart{Name: "div", Attrs: map[string]string{"class": "main", "id": "content"}, Raw: `<div class="main" id="content">`},
				TextChunk("text"),
				TagEnd{Name: "div", Raw: "</div>"},
			},
		},
		{
			name:  "invalid tag closure",
			input: "<div>text</span>",
			expected: []ContentChunk{
				TagStart{Name: "div", Attrs: map[string]string{}, Raw: "<div>"},
				TextChunk("text</span>"),
				TagEnd{Name: "div"},
			},
		},
		{
			name:  "mismatched nested tags",
			input: "<div><span>text</div></span>",
			expected: []ContentChunk{
				TagStart{Name: "div", Attrs: map[string]string{}, Raw: "<div>"},
				TagStart{Name: "span", Attrs: map[string]string{}, Raw: "<span>"},
				TextChunk("text"),
				TagEnd{Name: "span"},
				TagEnd{Name: "div", Raw: "</div>"},
				TextChunk("</span>"),
			},
		},
		{
			name:  "malformed attribute",
			input: `<div class="main id="content">text</div>`,
			expected: []ContentChunk{
				TextChunk(`<div class="main id="content">text</div>`),
			},
		},
		{
			name:  "unclosed tag",
			input: "<div>text",
			expected: []ContentChunk{
				TagStart{Name: "div", Attrs: map[string]string{}, Raw: "<div>"},
				TextChunk("text"),
				TagEnd{Name: "div"},
			},
		},
		{
			name:  "empty input",
			input: "",
		},
		{
			name:  "text only",
			input: "just some text",
			expected: []ContentChunk{
				TextChunk("just some text"),
			},
		},
		{
			name:  "invalid tag name",
			input: "<123>text</123>",
			expected: []ContentChunk{
				TextChunk("<123>text</123>"),
			},
		},
		{
			name:  "mixed content",
			input: "before<div>inner</div>after",
			expected: []ContentChunk{
				TextChunk("before"),
				TagStart{Name: "div", Attrs: map[string]string{}, Raw: "<div>"},
				TextChunk("inner"),
				TagEnd{Name: "div", Raw: "</div>"},
				TextChunk("after"),
			},
		},
		{
			name:     "text ending in <",
			input:    "a <",
			expected: []ContentChunk{TextChunk("a <")},
		},
		{
			name:     "text ending in an unfinished tag name",
			input:    "List<T",
			expected: []ContentChunk{TextChunk("List<T")},
		},
		{
			name:     "text ending in an unfinished attribute",
			input:    "x <name attr",
			expected: []ContentChunk{TextChunk("x <name attr")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewTagParser()
			reader := strings.NewReader(tt.input)

			var result []ContentChunk
			for chunk, err := range parser.Parse(reader) {
				assert.NoError(t, err)
				result = append(result, chunk)
			}

			// coallesce text chunks
			var coalesced []ContentChunk
			for i := 0; i < len(result); i++ {
				if i == 0 {
					coalesced = append(coalesced, result[i])
					continue
				}

				if text, ok := coalesced[len(coalesced)-1].(TextChunk); ok {
					if next, ok := result[i].(TextChunk); ok {
						coalesced[len(coalesced)-1] = TextChunk(string(text) + string(next))
						continue
					}
				}

				coalesced = append(coalesced, result[i])

			}

			assert.Equal(t, tt.expected, coalesced)
		})
	}
}
