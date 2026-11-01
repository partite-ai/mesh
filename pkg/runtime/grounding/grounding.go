package grounding

import (
	"context"
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"slices"

	"github.com/partite-ai/mesh/pkg/jsonpointer"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

//go:embed instructions.txt
var instructions string

var stripNumberRegex = regexp.MustCompile(`[^0-9.]`)
var stripTextRegex = regexp.MustCompile(`[^\p{L}\p{N}\s]+`)

type GroundingConfigurations struct {
	MinimumCitationCount int
	ValidateText         bool
}

func GetGroundingInstructions(messageTypes []serializable.Type) (string, bool) {
	needAddInstructions := slices.ContainsFunc(messageTypes, isGroundingEnabled)

	if needAddInstructions {
		return instructions, true
	}

	return "", false
}

func ValidateCitations(ctx context.Context, convo conversation.Conversation, history []model.MessagePart, toolInput serializable.Value, messageType serializable.Type) (serializable.Value, error) {
	citations, transformedInput, err := extractCitations(toolInput, messageType)
	if err != nil {
		return toolInput, err
	}

	var se sourceExtractor
	for _, h := range history {
		h.EncodeMessagePart(&se)
	}

	if se.err != nil {
		return toolInput, se.err
	}

	for _, c := range citations {
		var citationError error
		if c.resourceHandle != "" {
			citationError = validateResourceCitation(ctx, convo, c, se.sources)
		} else if c.toolCallID != "" {
			citationError = validateToolCallCitation(c, se.sources)
		} else if c.textChunkID == "" {
			citationError = validateTextChunkCitation(c, se.sources)
		}

		if citationError != nil {
			return toolInput, fmt.Errorf("invalid citation %s: %w", c.asTag(), citationError)
		}
	}

	return transformedInput, nil
}

func validateToolCallCitation(c *citation, sources []*source) error {
	var toolCall *source
	for _, s := range sources {
		if s.toolCallID == c.toolCallID {
			toolCall = s
			break
		}
	}

	if toolCall == nil {
		return fmt.Errorf("tool call not found: %s", c.toolCallID)
	}

	var value serializable.Value
	if len(toolCall.data) == 1 {
		value = toolCall.data[0]
	} else {
		value = serializable.NewList(toolCall.data...)
	}

	if c.jsonPointer != "" {
		ptr, err := jsonpointer.Parse(c.jsonPointer)

		if err != nil {
			return fmt.Errorf("invalid json_pointer: %w", err)
		}

		resolved, err := ptr.Eval(toolCall.data[0])
		if err != nil {
			return fmt.Errorf("failed to evaluate pointer: %w", err)
		}

		value = resolved
	}

	if c.validateText {
		if err := validateTextualMatch(value, c.content); err != nil {
			return err
		}
	}

	return nil
}

// validateResourceCitation checks a citation of a resource: the resource must
// be one the prompt referred to, and a json_pointer, if given, must select a
// field of its metadata.
func validateResourceCitation(ctx context.Context, convo conversation.Conversation, c *citation, sources []*source) error {
	referred := false
	for _, s := range sources {
		if s.ref != nil && s.ref.Type() == resource.ReferenceType && s.ref.ID() == c.resourceHandle {
			referred = true
			break
		}
	}
	if !referred {
		return fmt.Errorf("resource not found: %s", c.resourceHandle)
	}
	if c.jsonPointer == "" {
		return nil
	}

	ptr, err := jsonpointer.Parse(c.jsonPointer)
	if err != nil {
		return fmt.Errorf("invalid json_pointer: %w", err)
	}
	resources, err := convo.Resources(ctx)
	if err != nil {
		return fmt.Errorf("failed to get resources: %w", err)
	}
	grounded, ok := resource.Find(resources, c.resourceHandle)
	if !ok {
		return fmt.Errorf("resource not found: %s", c.resourceHandle)
	}
	// Only a server resource has metadata, its _meta.
	var meta serializable.VMap
	if withMeta, ok := grounded.Resource().(interface{ Meta() serializable.VMap }); ok {
		meta = withMeta.Meta()
	}
	resolved, err := ptr.Eval(meta)
	if err != nil {
		return fmt.Errorf("failed to evaluate pointer: %w", err)
	}
	if c.validateText {
		return validateTextualMatch(resolved, c.content)
	}
	return nil
}

func validateTextChunkCitation(c *citation, sources []*source) error {
	var chunk *source
	for _, s := range sources {
		if s.textChunkID == c.textChunkID {
			chunk = s
			break
		}
	}

	if chunk == nil {
		return fmt.Errorf("chunk not found: %s", c.toolCallID)
	}

	if c.validateText {
		if err := validateTextualMatch(serializable.VString(chunk.textContent), c.content); err != nil {
			return err
		}
	}

	return nil
}

func validateTextualMatch(expect serializable.Value, text string) error {
	switch v := expect.(type) {
	case serializable.VString:
		candidate := strings.ToLower(stripTextRegex.ReplaceAllString(text, ""))
		expected := strings.ToLower(stripTextRegex.ReplaceAllString(string(v), ""))
		if !strings.Contains(expected, candidate) {
			return fmt.Errorf("expected an exact substring of %q, got %q", string(v), text)
		}
	case serializable.VList:
		return fmt.Errorf("citing a list is not supported - try setting the json_pointer attribute to indicate the value within the list to cite")
	case serializable.VMap:
		return fmt.Errorf("citing a map is not supported - try setting the json_pointer attribute to indicate the value within the map to cite")
	case serializable.VInt:
		// strip all characters that are not digits or decimals from the text
		// and compare the result with the integer value

		stripped := stripNumberRegex.ReplaceAllString(text, "")
		parsed, err := strconv.ParseFloat(stripped, 64)
		if err != nil {
			return fmt.Errorf("expected %q, got %q", fmt.Sprint(int(v)), text)
		}

		if int(v) != int(parsed) {
			return fmt.Errorf("expected %q, got %q", fmt.Sprint(int(v)), text)
		}
	case serializable.VFloat:
		// strip all characters that are not digits or decimals from the text
		// and compare the result with the float value

		stripped := stripNumberRegex.ReplaceAllString(text, "")
		parsed, err := strconv.ParseFloat(stripped, 64)
		if err != nil {
			return fmt.Errorf("expected %q, got %q", fmt.Sprint(float64(v)), text)
		}

		if float64(v) != parsed {
			return fmt.Errorf("expected %q, got %q", fmt.Sprint(float64(v)), text)
		}
	case serializable.VBool:
		switch v {
		case true:
			if strings.EqualFold(text, "true") || strings.EqualFold(text, "yes") || strings.EqualFold(text, "1") || strings.EqualFold(text, "y") {
				return nil
			} else {
				return fmt.Errorf("expected %q, got %q", "true", text)
			}
		case false:
			if strings.EqualFold(text, "false") || strings.EqualFold(text, "no") || strings.EqualFold(text, "0") || strings.EqualFold(text, "n") {
				return nil
			} else {
				return fmt.Errorf("expected %q, got %q", "false", text)
			}
		}
	case serializable.VReference:
		return fmt.Errorf("reference comparison not supported")
	}

	return nil
}

func isGroundingEnabled(t serializable.Type) bool {
	switch t := t.(type) {
	case *serializable.TMap:
		for _, p := range t.Properties {
			if p.GroundingConfiguration != nil && p.GroundingConfiguration.Enabled {
				return true
			}
			if p.Type != nil && isGroundingEnabled(p.Type) {
				return true
			}
		}
	case *serializable.TList:
		return isGroundingEnabled(t.Items)
	}
	return false
}
