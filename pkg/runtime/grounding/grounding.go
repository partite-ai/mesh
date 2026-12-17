package grounding

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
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

// stripNumberRegex removes what a number is formatted with for display, such
// as a currency sign or thousands separators, and keeps its sign.
var stripNumberRegex = regexp.MustCompile(`[^0-9.\-]`)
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
	if !isGroundingEnabled(messageType) {
		return toolInput, nil
	}

	citations, transformedInput, err := extractCitations(toolInput, messageType)
	if err != nil {
		return toolInput, err
	}
	if len(citations) == 0 {
		return transformedInput, nil
	}

	var se sourceExtractor
	for _, h := range history {
		h.EncodeMessagePart(&se)
	}

	if se.err != nil {
		return toolInput, se.err
	}
	if err := readResultTexts(ctx, convo, se.sources); err != nil {
		return toolInput, err
	}

	for _, c := range citations {
		var citationError error
		switch {
		case c.resourceHandle != "":
			citationError = validateResourceCitation(ctx, convo, c, se.sources)
		case c.toolCallID != "":
			citationError = validateToolCallCitation(c, se.sources)
		case c.textChunkID != "":
			citationError = validateTextChunkCitation(c, se.sources)
		default:
			citationError = errors.New("the citation names no source: give it a tool_call_id, resource or text_chunk")
		}

		if citationError != nil {
			return toolInput, fmt.Errorf("invalid citation %s: %w", c.asTag(), citationError)
		}
	}

	return transformedInput, nil
}

// readResultTexts puts the text of each read result in the output of a tool
// call in place of its reference. The model is shown a read result as its
// text alone, in the tag of the read_resource call, so a citation of that call
// is checked against what it read.
func readResultTexts(ctx context.Context, convo conversation.Conversation, sources []*source) error {
	var referred []string
	for _, s := range sources {
		for _, value := range s.data {
			if ref, ok := value.(serializable.VReference); ok && s.toolCallID != "" && ref.Type() == resource.ReferenceType {
				referred = append(referred, ref.ID())
			}
		}
	}
	if len(referred) == 0 {
		return nil
	}
	handles, err := convo.ResourcesByHandle(ctx, referred...)
	if err != nil {
		return fmt.Errorf("failed to get resources: %w", err)
	}

	for _, s := range sources {
		if s.toolCallID == "" {
			continue
		}
		copied := false
		for i, value := range s.data {
			ref, ok := value.(serializable.VReference)
			if !ok || ref.Type() != resource.ReferenceType {
				continue
			}
			h, ok := resource.Find(handles, ref.ID())
			if !ok || h.Resource().ReferableByModel() || !resource.IsText(h.Resource().Summary().MediaType) {
				continue
			}
			opener, ok := h.Resource().(resource.Opener)
			if !ok {
				continue
			}
			rc, err := opener.Open(ctx)
			if errors.Is(err, resource.ErrContentNotFound) {
				continue
			}
			if err != nil {
				return fmt.Errorf("failed to read resource %s: %w", ref.ID(), err)
			}
			text, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return fmt.Errorf("failed to read resource %s: %w", ref.ID(), err)
			}
			// The output is the history's own, so it is copied before it
			// changes.
			if !copied {
				s.data = slices.Clone(s.data)
				copied = true
			}
			s.data[i] = serializable.VString(text)
		}
	}
	return nil
}

// validateToolCallCitation checks a citation of a tool call. The model is
// shown each value of the call's output in a tag of its own and doesn't say
// which it cites, so the citation holds if it holds of any of them.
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
	if len(toolCall.data) == 0 {
		return fmt.Errorf("tool call %s returned nothing to cite", c.toolCallID)
	}

	var ptr *jsonpointer.Pointer
	if c.jsonPointer != "" {
		var err error
		if ptr, err = jsonpointer.Parse(c.jsonPointer); err != nil {
			return fmt.Errorf("invalid json_pointer: %w", err)
		}
	}
	// A mismatch of a value the pointer selects says more than a value the
	// pointer doesn't select, so it is the error returned.
	var pointerErr, matchErr error
	for _, value := range toolCall.data {
		if c.jsonPointer != "" {
			selected, err := ptr.Eval(value)
			if err != nil {
				if pointerErr == nil {
					pointerErr = fmt.Errorf("failed to evaluate pointer: %w", err)
				}
				continue
			}
			value = selected
		}
		if !c.validateText {
			return nil
		}
		err := validateTextualMatch(value, c.content)
		if err == nil {
			return nil
		}
		if matchErr == nil {
			matchErr = err
		}
	}
	if matchErr != nil {
		return matchErr
	}
	return pointerErr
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
	found, err := convo.ResourcesByHandle(ctx, c.resourceHandle)
	if err != nil {
		return fmt.Errorf("failed to get resources: %w", err)
	}
	if len(found) == 0 {
		return fmt.Errorf("resource not found: %s", c.resourceHandle)
	}
	grounded := found[0]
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
		return fmt.Errorf("chunk not found: %s", c.textChunkID)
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
		if strings.TrimSpace(candidate) == "" {
			return fmt.Errorf("the citation of %q holds no text", string(v))
		}
		expected := strings.ToLower(stripTextRegex.ReplaceAllString(string(v), ""))
		if !strings.Contains(expected, candidate) {
			return fmt.Errorf("expected an exact substring of %q, got %q", string(v), text)
		}
	case serializable.VList:
		return fmt.Errorf("citing a list is not supported - try setting the json_pointer attribute to indicate the value within the list to cite")
	case serializable.VMap:
		return fmt.Errorf("citing a map is not supported - try setting the json_pointer attribute to indicate the value within the map to cite")
	case serializable.VInt:
		stripped := stripNumberRegex.ReplaceAllString(text, "")
		parsed, err := strconv.ParseFloat(stripped, 64)
		if err != nil {
			return fmt.Errorf("expected %q, got %q", fmt.Sprint(int(v)), text)
		}

		if float64(v) != parsed {
			return fmt.Errorf("expected %q, got %q", fmt.Sprint(int(v)), text)
		}
	case serializable.VFloat:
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
