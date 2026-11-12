package boundary

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
)

// messageTemplate is a rule's message, with the CEL expressions it embeds as
// ${...}. $${ writes a literal ${.
type messageTemplate struct {
	parts []messagePart
}

// messagePart is text, or an expression whose value is put in its place.
type messagePart struct {
	text       string
	expression *expression
}

// compileMessage compiles the expressions a message embeds. note is told of
// each compiled expression, with its source, for its warnings.
func compileMessage(env *cel.Env, source string, note func(source string, compiled *expression)) (*messageTemplate, error) {
	template := &messageTemplate{}
	var text strings.Builder
	rest := source
	for {
		i := strings.Index(rest, "${")
		if i < 0 {
			text.WriteString(rest)
			break
		}
		if i > 0 && rest[i-1] == '$' {
			text.WriteString(rest[:i-1])
			text.WriteString("${")
			rest = rest[i+2:]
			continue
		}
		text.WriteString(rest[:i])
		end, err := expressionEnd(rest[i+2:])
		if err != nil {
			return nil, err
		}
		embedded := strings.TrimSpace(rest[i+2 : i+2+end])
		if embedded == "" {
			return nil, errors.New("${} embeds no expression")
		}
		compiled, err := compileValue(env, embedded)
		if err != nil {
			return nil, fmt.Errorf("${%s}: %w", embedded, err)
		}
		note(embedded, compiled)
		if text.Len() > 0 {
			template.parts = append(template.parts, messagePart{text: text.String()})
			text.Reset()
		}
		template.parts = append(template.parts, messagePart{expression: compiled})
		rest = rest[i+2+end+1:]
	}
	if text.Len() > 0 {
		template.parts = append(template.parts, messagePart{text: text.String()})
	}
	return template, nil
}

// expressionEnd is where the } that closes an embedded expression is in s,
// which starts just after its ${. Braces inside the expression, and anything
// in its string literals, don't close it.
func expressionEnd(s string) (int, error) {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			switch c {
			case '\\':
				i++
			case quote:
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '{':
			depth++
		case c == '}':
			if depth == 0 {
				return i, nil
			}
			depth--
		}
	}
	return 0, errors.New("a ${ has no closing }")
}

// render is the message with each embedded expression's value in its place:
// a string as it is, anything else as JSON. An expression that fails, such as
// one reading a claim the caller's token doesn't have, is ?.
func (m *messageTemplate) render(c *check, vars map[string]any) string {
	if m == nil {
		return ""
	}
	var out strings.Builder
	for _, part := range m.parts {
		if part.expression == nil {
			out.WriteString(part.text)
			continue
		}
		out.WriteString(part.expression.text(c, vars))
	}
	return out.String()
}

// text is the expression's value as a message shows it.
func (e *expression) text(c *check, vars map[string]any) string {
	value, err := e.run(c, vars)
	if err != nil {
		return "?"
	}
	if s, ok := value.(types.String); ok {
		return string(s)
	}
	native, err := jsonOf(value)
	if err != nil {
		return "?"
	}
	encoded, err := json.Marshal(native)
	if err != nil {
		return "?"
	}
	return string(encoded)
}
