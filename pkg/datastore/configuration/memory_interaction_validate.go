package configuration

import (
	"fmt"
	"github.com/partite-ai/mesh/pkg/memory"
	"strings"
)

// CheckMemoryInteractionProfile reports whether a profile describes something
// the runtime can build.
//
// The rules are checked here rather than in the API, so that every caller
// applies the same ones: a profile is the configuration of an agent, and a
// profile that cannot be built would fail at the moment a conversation runs
// rather than at the moment somebody wrote it.
func CheckMemoryInteractionProfile(p *MemoryInteractionProfile) error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("a memory interaction profile with no name")
	}
	if p.ConversationHistory != nil && p.ConversationHistory.TokenBudget <= 0 {
		return fmt.Errorf("conversation history with a token budget of %d, want a positive number",
			p.ConversationHistory.TokenBudget)
	}

	// A tool name is shown to the model, and two tools of one name leave it
	// with no way to call either. The write tools share the space with the
	// query tools, because both become tools of the same agent.
	names := make(map[string]bool, len(p.QueryTools)+len(p.WriteTools))
	claim := func(name string) error {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("a memory tool with no name")
		}
		if names[name] {
			return fmt.Errorf("two memory tools named %q", name)
		}
		names[name] = true
		return nil
	}

	seen := make(map[string]bool, len(p.ContextInjections))
	for i := range p.ContextInjections {
		injection := &p.ContextInjections[i]
		if strings.TrimSpace(injection.Name) == "" {
			return fmt.Errorf("a memory context injection with no name")
		}
		if seen[injection.Name] {
			return fmt.Errorf("two memory context injections named %q", injection.Name)
		}
		seen[injection.Name] = true
		if injection.TokenBudget <= 0 {
			return fmt.Errorf("the memory context injection %q has a token budget of %d, want a positive number",
				injection.Name, injection.TokenBudget)
		}
		if err := checkRecordTypes(injection.RecordTypes); err != nil {
			return fmt.Errorf("the memory context injection %q: %w", injection.Name, err)
		}
		if err := checkSelection(injection.Selection); err != nil {
			return fmt.Errorf("the memory context injection %q: %w", injection.Name, err)
		}
		if err := checkQuerySource(injection.Query); err != nil {
			return fmt.Errorf("the memory context injection %q: %w", injection.Name, err)
		}
	}

	for i := range p.QueryTools {
		tool := &p.QueryTools[i]
		if err := claim(tool.ToolName); err != nil {
			return err
		}
		if strings.TrimSpace(tool.Description) == "" {
			return fmt.Errorf("the memory query tool %q has no description, which is what tells a model when to call it", tool.ToolName)
		}
		if err := checkRecordTypes(tool.RecordTypes); err != nil {
			return fmt.Errorf("the memory query tool %q: %w", tool.ToolName, err)
		}
		if err := checkSelection(tool.Selection); err != nil {
			return fmt.Errorf("the memory query tool %q: %w", tool.ToolName, err)
		}
		if err := checkQueryToolBudget(tool); err != nil {
			return fmt.Errorf("the memory query tool %q: %w", tool.ToolName, err)
		}
	}

	for i := range p.WriteTools {
		tool := &p.WriteTools[i]
		if err := claim(tool.ToolName); err != nil {
			return err
		}
		if strings.TrimSpace(tool.Description) == "" {
			return fmt.Errorf("the memory write tool %q has no description, which is what tells a model when to call it", tool.ToolName)
		}
		for _, mapping := range tool.TagMappings {
			if err := checkTagMapping(mapping); err != nil {
				return fmt.Errorf("the memory write tool %q: %w", tool.ToolName, err)
			}
		}
	}

	// Expansion reads further around what an injection or a query tool
	// returned, so a profile that holds neither has nothing to expand.
	if p.AllowExpansion && len(p.ContextInjections) == 0 && len(p.QueryTools) == 0 {
		return fmt.Errorf("a profile that allows expansion with no context injection and no query tool," +
			" so there is nothing to expand")
	}
	return nil
}

// checkRecordTypes reports whether a set of record types is one the runtime can
// read.
func checkRecordTypes(types []memory.RecordType) error {
	if len(types) == 0 {
		return fmt.Errorf("no record types, want at least one")
	}
	seen := make(map[memory.RecordType]bool, len(types))
	for _, t := range types {
		switch t {
		case memory.RecordTypeChunk, memory.RecordTypeFact, memory.RecordTypeObservation:
		default:
			return fmt.Errorf("the record type %q, which is not a kind of memory record", t)
		}
		if seen[t] {
			return fmt.Errorf("the record type %q two times", t)
		}
		seen[t] = true
	}
	return nil
}

// checkSelection reports whether a selection holds what its kind needs.
func checkSelection(s memory.Selection) error {
	switch s.Kind {
	case memory.SelectionKindAll:
		if len(s.Tags) != 0 {
			return fmt.Errorf("a selection of every record with %d tags, which only a tag selection holds",
				len(s.Tags))
		}
	case memory.SelectionKindTags:
		if len(s.Tags) == 0 {
			return fmt.Errorf("a tag selection with no tags")
		}
		for _, tag := range s.Tags {
			if err := checkSelectionTag(tag); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("a selection of no kind: %d", s.Kind)
	}
	return nil
}

// checkSelectionTag reports whether one tag of a selection holds what its
// source needs.
func checkSelectionTag(t memory.SelectionTag) error {
	if t.TagKey == "" {
		return fmt.Errorf("a selection tag with no tag key, which is the key it queries the store by")
	}
	switch t.Source {
	case memory.TagSourceKindFixed:
		if t.TagValue == "" {
			return fmt.Errorf("the fixed selection tag %q with no tag value", t.TagKey)
		}
		if t.RequestTagKey != "" {
			return fmt.Errorf("the fixed selection tag %q reads the request tag %q,"+
				" which only a request tag source reads", t.TagKey, t.RequestTagKey)
		}
	case memory.TagSourceKindRequestTag:
		if t.TagValue != "" {
			return fmt.Errorf("the selection tag %q holds the value %q, which the request supplies",
				t.TagKey, t.TagValue)
		}
	default:
		return fmt.Errorf("the selection tag %q comes from no source: %d", t.TagKey, t.Source)
	}
	return nil
}

// checkQuerySource reports whether a query source holds what its kind needs.
func checkQuerySource(q memory.QuerySource) error {
	switch q.Kind {
	case memory.QuerySourceKindFixed:
		if strings.TrimSpace(q.Text) == "" {
			return fmt.Errorf("a fixed query with no text")
		}
	case memory.QuerySourceKindDerived:
		if q.Text != "" {
			return fmt.Errorf("a derived query with the text %q, which only a fixed query holds", q.Text)
		}
	default:
		return fmt.Errorf("a query of no kind: %d", q.Kind)
	}
	return nil
}

// checkQueryToolBudget reports whether a query tool gives one amount of memory
// to return: a budget of its own, or a budget for each level it offers.
func checkQueryToolBudget(tool *memory.QueryTool) error {
	switch {
	case tool.TokenBudget > 0 && len(tool.EffortLevels) > 0:
		return fmt.Errorf("a token budget and effort levels, want one of the two")
	case tool.TokenBudget > 0:
		return nil
	case len(tool.EffortLevels) == 0:
		return fmt.Errorf("no token budget and no effort levels, want one of the two")
	}

	seen := make(map[string]bool, len(tool.EffortLevels))
	for _, level := range tool.EffortLevels {
		if strings.TrimSpace(level.Level) == "" {
			return fmt.Errorf("an effort level with no name")
		}
		if seen[level.Level] {
			return fmt.Errorf("two effort levels named %q", level.Level)
		}
		seen[level.Level] = true
		if level.TokenBudget <= 0 {
			return fmt.Errorf("the effort level %q has a token budget of %d, want a positive number",
				level.Level, level.TokenBudget)
		}
	}
	return nil
}

// checkTagMapping reports whether a tag mapping holds what its kind needs.
func checkTagMapping(m memory.TagMapping) error {
	switch m.Kind {
	case memory.TagMappingKindAllFromRequest:
		if len(m.Keys) > 0 || m.TagKey != "" || m.TagValue != "" {
			return fmt.Errorf("a mapping of every tag of the request that also names tags")
		}
	case memory.TagMappingKindKeysFromRequest:
		if len(m.Keys) == 0 {
			return fmt.Errorf("a mapping of tags of the request that names no key")
		}
		for _, key := range m.Keys {
			if strings.TrimSpace(key) == "" {
				return fmt.Errorf("a mapping with an empty tag key")
			}
		}
		if m.TagKey != "" || m.TagValue != "" {
			return fmt.Errorf("a mapping of tags of the request with the fixed tag %q:%q", m.TagKey, m.TagValue)
		}
	case memory.TagMappingKindFixed:
		if m.TagKey == "" {
			return fmt.Errorf("a fixed tag with no key")
		}
		if m.TagValue == "" {
			return fmt.Errorf("a fixed tag with no value")
		}
		if len(m.Keys) > 0 {
			return fmt.Errorf("a fixed tag that also names keys of the request")
		}
	default:
		return fmt.Errorf("a tag mapping of no kind: %d", m.Kind)
	}
	return nil
}
