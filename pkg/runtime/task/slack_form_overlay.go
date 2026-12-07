package task

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// checkSlackOverlays checks the overlays of a surface against its blocks and the input type.
func checkSlackOverlays(s *SlackBlockKitSurface, blocks []map[string]any, input *serializable.TMap) error {
	if len(s.Overlays) == 0 {
		return nil
	}
	byID := make(map[string]map[string]any, len(blocks))
	for _, b := range blocks {
		if id, ok := b["block_id"].(string); ok {
			byID[id] = b
		}
	}
	env, err := overlayCheckEnv(input)
	if err != nil {
		return err
	}

	for _, id := range sortedKeys(s.Overlays) {
		block, ok := byID[id]
		if !ok {
			return fmt.Errorf("overlays: %q is not a block_id", id)
		}
		values := s.Overlays[id]
		pointers := sortedKeys(values)
		for _, pointer := range pointers {
			for _, other := range pointers {
				if strings.HasPrefix(pointer, other+"/") {
					return fmt.Errorf("overlays of block %q: %q is inside %q", id, pointer, other)
				}
			}
			if err := checkSlackOverlayPointer(block, pointer); err != nil {
				return fmt.Errorf("overlay %q of block %q: %w", pointer, id, err)
			}
			_, issues := env.Compile(values[pointer])
			if issues != nil && issues.Err() != nil {
				return fmt.Errorf("overlay %q of block %q: %w", pointer, id, issues.Err())
			}
		}
	}
	return nil
}

// checkSlackOverlayPointer checks that the parent exists and the overlay
// preserves the IDs and types of the block and its elements. Replacing a
// container could swap two elements with the same type.
func checkSlackOverlayPointer(block map[string]any, pointer string) error {
	tokens, ok := pointerTokens(pointer)
	if !ok {
		return fmt.Errorf("not a JSON pointer")
	}
	last := tokens[len(tokens)-1]
	if len(tokens) == 1 && (last == "type" || last == "block_id") {
		return fmt.Errorf("an overlay cannot set the block's %s", last)
	}
	if last == "action_id" {
		return fmt.Errorf("an overlay cannot set an action_id")
	}
	var parent any = block
	for _, token := range tokens[:len(tokens)-1] {
		next, ok := pointerChild(parent, token)
		if !ok {
			return fmt.Errorf("the block has no %q", token)
		}
		parent = next
	}
	var target any
	switch p := parent.(type) {
	case map[string]any:
		if _, element := p["action_id"].(string); element && last == "type" {
			return fmt.Errorf("an overlay cannot set an element's type")
		}
		target = p[last]
	case []any:
		i, err := strconv.Atoi(last)
		if err != nil || i < 0 || i >= len(p) {
			return fmt.Errorf("%q is not an index of the list", last)
		}
		target = p[i]
	default:
		return fmt.Errorf("its parent is not an object or a list")
	}
	if holdsSlackElement(target) {
		return fmt.Errorf("an overlay cannot replace an element or a value that contains one")
	}
	return nil
}

// holdsSlackElement reports whether a value is an element, or holds one at any depth.
func holdsSlackElement(v any) bool {
	var elements []slackElement
	walkSlackElements(v, "", false, &elements)
	return len(elements) > 0
}

// applySlackOverlays evaluates the overlays of a surface on the task input and
// writes each result into its block. An empty optional removes the value at the
// pointer. It changes the blocks in place.
func applySlackOverlays(s *SlackBlockKitSurface, blocks []map[string]any, env *cel.Env, vars map[string]any) error {
	byID := make(map[string]map[string]any, len(blocks))
	for _, b := range blocks {
		if id, ok := b["block_id"].(string); ok {
			byID[id] = b
		}
	}
	for _, id := range sortedKeys(s.Overlays) {
		block, ok := byID[id]
		if !ok {
			return fmt.Errorf("overlays: %q is not a block_id", id)
		}
		values := s.Overlays[id]
		for _, pointer := range sortedKeys(values) {
			v, present, err := evalOverlay(env, values[pointer], vars)
			if err != nil {
				return fmt.Errorf("overlay %q of block %q: %w", pointer, id, err)
			}
			setAtPointer(block, pointer, v, present)
		}
		dropRemoved(block)
	}
	return nil
}
