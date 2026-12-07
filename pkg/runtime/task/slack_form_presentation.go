package task

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// slackPresentation returns the content of a slack_block_kit presentation:
// {"open": {surface, blocks, outputs}} for a message form, and
// {"open": {surface, blocks, title, submit}} for a modal form. The blocks have
// the overlays applied, and each expression of an output is replaced by its
// result. An error that comes from the task input is a *UIFormInputError. A nil
// output type skips the check of the results against the output type.
func slackPresentation(f *SlackBlockKitForm, input serializable.Value, output serializable.Type) (serializable.Value, error) {
	s := f.Open
	blocks, err := decodeSlackBlocks(s.Blocks)
	if err != nil {
		return nil, err
	}
	outputs := make(map[string]map[string]slackOutputValue, len(s.Outputs))
	for _, id := range sortedKeys(s.Outputs) {
		if outputs[id], err = parseSlackOutput(s.Outputs[id]); err != nil {
			return nil, fmt.Errorf("output of %q: %w", id, err)
		}
	}
	var submit map[string]slackOutputValue
	if s.Submit != nil {
		if submit, err = parseSlackOutput(s.Submit.Output); err != nil {
			return nil, fmt.Errorf("output of submit: %w", err)
		}
	}

	env, err := overlayRunEnv()
	if err != nil {
		return nil, err
	}
	if input == nil {
		input = serializable.NewMap()
	}
	vars := map[string]any{"input": input}

	written := slackElements(blocks)
	if err := applySlackOverlays(s, blocks, env, vars); err != nil {
		return nil, &UIFormInputError{Err: err}
	}
	if err := checkSlackElementsKept(written, slackElements(blocks)); err != nil {
		return nil, &UIFormInputError{Err: err}
	}

	open := map[string]any{"surface": s.Surface, "blocks": blocks}
	if s.Submit != nil {
		out, err := evalSlackOutput(submit, env, vars, output)
		if err != nil {
			return nil, &UIFormInputError{Err: fmt.Errorf("output of submit: %w", err)}
		}
		open["title"] = s.Title
		open["submit"] = map[string]any{"text": s.Submit.Text, "output": out}
	} else {
		evaluated := make(map[string]any, len(outputs))
		for _, id := range sortedKeys(outputs) {
			if evaluated[id], err = evalSlackOutput(outputs[id], env, vars, output); err != nil {
				return nil, &UIFormInputError{Err: fmt.Errorf("output of %q: %w", id, err)}
			}
		}
		open["outputs"] = evaluated
	}

	b, err := json.Marshal(map[string]any{"open": open})
	if err != nil {
		// An overlay or an expression can give a number that JSON cannot
		// hold, such as NaN.
		return nil, &UIFormInputError{Err: err}
	}
	return serializable.ReadRawJSON(bytes.NewReader(b))
}

// checkSlackElementsKept checks that the overlays kept the elements of the
// blocks as written: the same action_ids, each with the same type.
func checkSlackElementsKept(written, applied []slackElement) error {
	types := make(map[string]string, len(written))
	for _, e := range written {
		types[e.ActionID] = e.Type
	}
	seen := make(map[string]bool, len(applied))
	for _, e := range applied {
		want, ok := types[e.ActionID]
		switch {
		case !ok:
			return fmt.Errorf("the overlays add the element %q", e.ActionID)
		case seen[e.ActionID]:
			return fmt.Errorf("the overlays add a second element %q", e.ActionID)
		case e.Type != want:
			return fmt.Errorf("the overlays change the type of the element %q from %q to %q", e.ActionID, want, e.Type)
		}
		seen[e.ActionID] = true
	}
	for _, e := range written {
		if !seen[e.ActionID] {
			return fmt.Errorf("the overlays remove the element %q", e.ActionID)
		}
	}
	return nil
}
