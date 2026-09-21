package memory

import (
	"fmt"
	"slices"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// budget is how many tokens one call may return: the tool's own budget, or the
// budget of the effort level the call asked for.
func (tool QueryTool) budget(args serializable.VMap) (int, error) {
	if len(tool.EffortLevels) == 0 {
		return tool.TokenBudget, nil
	}
	asked, err := readStringArgument(args, effortParameter)
	if err != nil {
		return 0, err
	}
	for _, level := range tool.EffortLevels {
		if level.Level == asked {
			return level.TokenBudget, nil
		}
	}
	names := make([]string, 0, len(tool.EffortLevels))
	for _, level := range tool.EffortLevels {
		names = append(names, level.Level)
	}
	return 0, fmt.Errorf("%s is %q, want one of %s", effortParameter, asked, strings.Join(names, ", "))
}

// queryParameter is what a query tool searches for, and effortParameter names
// how much it returns.
const (
	queryParameter  = "query"
	effortParameter = "effort"
)

// input is the shape of a call to this query tool: what to search for,
// and how much to return if the tool offers a choice.
func (tool QueryTool) input() messagetype.MessageType {
	levels := make([]string, 0, len(tool.EffortLevels))
	for _, level := range tool.EffortLevels {
		levels = append(levels, level.Level)
	}
	return queryToolType{levels: levels}
}

// A queryToolType is the input of a query tool.
//
// It is written by hand rather than generated because a tool's effort levels
// are a fixed set, and listing them in the schema keeps the model to one of
// them. The level is checked again when the tool is called: a schema says what
// to send, but nothing forces a model to send it.
type queryToolType struct {
	levels []string
}

var _ messagetype.MessageType = queryToolType{}

func (t queryToolType) EncodeJSONSchema() map[string]any {
	properties := map[string]any{
		queryParameter: map[string]any{
			"type": "string",
			"description": "What to search the memory for. " +
				"It is matched against the words of what is remembered and against what they mean, " +
				"so a phrase of the thing itself finds more than a question about it.",
		},
	}
	required := []any{queryParameter}

	if len(t.levels) > 0 {
		levels := make([]any, 0, len(t.levels))
		for _, level := range t.levels {
			levels = append(levels, level)
		}
		properties[effortParameter] = map[string]any{
			"type":        "string",
			"enum":        levels,
			"description": "How much to read. Ask for more where the answer needs it.",
		}
		required = append(required, effortParameter)
	}

	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}

func (t queryToolType) Validate(args serializable.VMap) error {
	query, err := readStringArgument(args, queryParameter)
	if err != nil {
		return err
	}
	if strings.TrimSpace(query) == "" {
		return fmt.Errorf("%s is empty", queryParameter)
	}
	if len(t.levels) == 0 {
		return nil
	}
	effort, err := readStringArgument(args, effortParameter)
	if err != nil {
		return err
	}
	if !slices.Contains(t.levels, effort) {
		return fmt.Errorf("%s is %q, want one of %s", effortParameter, effort, strings.Join(t.levels, ", "))
	}
	return nil
}
