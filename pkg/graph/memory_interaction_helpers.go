package graph

import (
	"fmt"
	"github.com/partite-ai/mesh/pkg/memory"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// The conversions below turn a memory interaction profile between what the
// configuration stores and what the API returns. The API names each kind, and the
// configuration numbers them, so neither side reads the other's spelling.

func memoryRecordTypeOf(t model.MemoryRecordType) (memory.RecordType, error) {
	switch t {
	case model.MemoryRecordTypeChunk:
		return memory.RecordTypeChunk, nil
	case model.MemoryRecordTypeFact:
		return memory.RecordTypeFact, nil
	case model.MemoryRecordTypeObservation:
		return memory.RecordTypeObservation, nil
	default:
		return "", fmt.Errorf("unknown memory record type: %v", t)
	}
}

func apiMemoryRecordType(t memory.RecordType) (model.MemoryRecordType, error) {
	switch t {
	case memory.RecordTypeChunk:
		return model.MemoryRecordTypeChunk, nil
	case memory.RecordTypeFact:
		return model.MemoryRecordTypeFact, nil
	case memory.RecordTypeObservation:
		return model.MemoryRecordTypeObservation, nil
	default:
		return "", fmt.Errorf("unknown memory record type: %v", t)
	}
}

func memoryRecordTypesOf(types []model.MemoryRecordType) ([]memory.RecordType, error) {
	out := make([]memory.RecordType, len(types))
	for i, t := range types {
		held, err := memoryRecordTypeOf(t)
		if err != nil {
			return nil, err
		}
		out[i] = held
	}
	return out, nil
}

func apiMemoryRecordTypes(types []memory.RecordType) ([]model.MemoryRecordType, error) {
	out := make([]model.MemoryRecordType, len(types))
	for i, t := range types {
		held, err := apiMemoryRecordType(t)
		if err != nil {
			return nil, err
		}
		out[i] = held
	}
	return out, nil
}

func memorySelectionOf(in *model.MemorySelectionInput) (memory.Selection, error) {
	if in == nil {
		return memory.Selection{}, fmt.Errorf("a memory interaction with no selection")
	}
	var out memory.Selection
	switch in.Kind {
	case model.MemorySelectionKindAll:
		out.Kind = memory.SelectionKindAll
	case model.MemorySelectionKindTags:
		out.Kind = memory.SelectionKindTags
	default:
		return out, fmt.Errorf("unknown memory selection kind: %v", in.Kind)
	}
	for _, held := range in.Tags.Value() {
		if held == nil {
			return out, fmt.Errorf("a memory selection tag with no fields")
		}
		tag := memory.SelectionTag{
			TagKey:        held.TagKey,
			TagValue:      stringOf(held.TagValue),
			RequestTagKey: stringOf(held.RequestTagKey),
		}
		switch held.Source {
		case model.MemoryTagSourceFixed:
			tag.Source = memory.TagSourceKindFixed
		case model.MemoryTagSourceRequestTag:
			tag.Source = memory.TagSourceKindRequestTag
		default:
			return out, fmt.Errorf("unknown memory tag source: %v", held.Source)
		}
		out.Tags = append(out.Tags, tag)
	}
	return out, nil
}

func apiMemorySelection(s memory.Selection) (*model.MemorySelection, error) {
	out := &model.MemorySelection{}
	switch s.Kind {
	case memory.SelectionKindAll:
		out.Kind = model.MemorySelectionKindAll
	case memory.SelectionKindTags:
		out.Kind = model.MemorySelectionKindTags
	default:
		return nil, fmt.Errorf("unknown memory selection kind: %v", s.Kind)
	}
	for _, held := range s.Tags {
		tag := &model.MemorySelectionTag{
			TagKey:        held.TagKey,
			TagValue:      optionalString(held.TagValue),
			RequestTagKey: optionalString(held.RequestTagKey),
		}
		switch held.Source {
		case memory.TagSourceKindFixed:
			tag.Source = model.MemoryTagSourceFixed
		case memory.TagSourceKindRequestTag:
			tag.Source = model.MemoryTagSourceRequestTag
		default:
			return nil, fmt.Errorf("unknown memory tag source: %v", held.Source)
		}
		out.Tags = append(out.Tags, tag)
	}
	return out, nil
}

func memoryQuerySourceOf(in *model.MemoryQuerySourceInput) (memory.QuerySource, error) {
	if in == nil {
		return memory.QuerySource{}, fmt.Errorf("a memory interaction with no query source")
	}
	out := memory.QuerySource{Text: stringOf(in.Text)}
	switch in.Kind {
	case model.MemoryQuerySourceKindFixed:
		out.Kind = memory.QuerySourceKindFixed
	case model.MemoryQuerySourceKindDerived:
		out.Kind = memory.QuerySourceKindDerived
	default:
		return out, fmt.Errorf("unknown memory query source kind: %v", in.Kind)
	}
	return out, nil
}

func apiMemoryQuerySource(q memory.QuerySource) (*model.MemoryQuerySource, error) {
	out := &model.MemoryQuerySource{Text: optionalString(q.Text)}
	switch q.Kind {
	case memory.QuerySourceKindFixed:
		out.Kind = model.MemoryQuerySourceKindFixed
	case memory.QuerySourceKindDerived:
		out.Kind = model.MemoryQuerySourceKindDerived
	default:
		return nil, fmt.Errorf("unknown memory query source kind: %v", q.Kind)
	}
	return out, nil
}

func memoryTagMappingOf(in *model.MemoryTagMappingInput) (memory.TagMapping, error) {
	if in == nil {
		return memory.TagMapping{}, fmt.Errorf("a memory write tool with an empty tag mapping")
	}
	out := memory.TagMapping{
		Keys:     in.Keys.Value(),
		TagKey:   stringOf(in.TagKey),
		TagValue: stringOf(in.TagValue),
	}
	switch in.Kind {
	case model.MemoryTagMappingKindAllFromRequest:
		out.Kind = memory.TagMappingKindAllFromRequest
	case model.MemoryTagMappingKindKeysFromRequest:
		out.Kind = memory.TagMappingKindKeysFromRequest
	case model.MemoryTagMappingKindFixed:
		out.Kind = memory.TagMappingKindFixed
	default:
		return out, fmt.Errorf("unknown memory tag mapping kind: %v", in.Kind)
	}
	return out, nil
}

func apiMemoryTagMapping(m memory.TagMapping) (*model.MemoryTagMapping, error) {
	out := &model.MemoryTagMapping{
		Keys:     m.Keys,
		TagKey:   optionalString(m.TagKey),
		TagValue: optionalString(m.TagValue),
	}
	if out.Keys == nil {
		out.Keys = []string{}
	}
	switch m.Kind {
	case memory.TagMappingKindAllFromRequest:
		out.Kind = model.MemoryTagMappingKindAllFromRequest
	case memory.TagMappingKindKeysFromRequest:
		out.Kind = model.MemoryTagMappingKindKeysFromRequest
	case memory.TagMappingKindFixed:
		out.Kind = model.MemoryTagMappingKindFixed
	default:
		return nil, fmt.Errorf("unknown memory tag mapping kind: %v", m.Kind)
	}
	return out, nil
}

func memoryConversationHistoryOf(in graphql.Omittable[*model.MemoryConversationHistoryInput]) (*memory.ConversationHistoryInjection, error) {
	if !in.IsSet() || in.Value() == nil {
		return nil, nil
	}
	held := in.Value()
	out := &memory.ConversationHistoryInjection{TokenBudget: held.TokenBudget}
	switch held.Selection {
	case model.MemoryHistorySelectionKindRecent:
		out.Selection = memory.HistorySelectionKindRecent
	case model.MemoryHistorySelectionKindRelevant:
		out.Selection = memory.HistorySelectionKindRelevant
		query, err := memoryQuerySourceOf(held.Query.Value())
		if err != nil {
			return nil, fmt.Errorf("the conversation history of this profile keeps the turns that answer the request, and states no query: %w", err)
		}
		out.Query = query
	default:
		return nil, fmt.Errorf("unknown memory history selection kind: %v", held.Selection)
	}
	return out, nil
}

// apiMemoryConversationHistory returns what a profile asks for of the
// conversation, as the API returns it.
func apiMemoryConversationHistory(in *memory.ConversationHistoryInjection) (*model.MemoryConversationHistory, error) {
	if in == nil {
		return nil, nil
	}
	out := &model.MemoryConversationHistory{
		TokenBudget: in.TokenBudget,
		Selection:   model.MemoryHistorySelectionKindRecent,
	}
	// A history that keeps the newest turns searches for nothing, so it holds
	// no query and reports none. Reading one would read a query source of no
	// kind, which is what a history that was never given one holds.
	if in.Selection != memory.HistorySelectionKindRelevant {
		return out, nil
	}
	out.Selection = model.MemoryHistorySelectionKindRelevant
	query, err := apiMemoryQuerySource(in.Query)
	if err != nil {
		return nil, err
	}
	out.Query = query
	return out, nil
}

func memoryContextInjectionsOf(in []*model.MemoryContextInjectionInput) ([]memory.ContextInjection, error) {
	out := make([]memory.ContextInjection, 0, len(in))
	for _, injection := range in {
		if injection == nil {
			return nil, fmt.Errorf("an empty memory context injection")
		}
		types, err := memoryRecordTypesOf(injection.RecordTypes)
		if err != nil {
			return nil, err
		}
		selection, err := memorySelectionOf(injection.Selection)
		if err != nil {
			return nil, err
		}
		query, err := memoryQuerySourceOf(injection.Query)
		if err != nil {
			return nil, err
		}
		var description string
		if held := injection.Description.Value(); held != nil {
			description = *held
		}
		out = append(out, memory.ContextInjection{
			Name:        injection.Name,
			Description: description,
			TokenBudget: injection.TokenBudget,
			RecordTypes: types,
			Selection:   selection,
			Query:       query,
		})
	}
	return out, nil
}

func memoryQueryToolsOf(in []*model.MemoryQueryToolInput) ([]memory.QueryTool, error) {
	out := make([]memory.QueryTool, 0, len(in))
	for _, tool := range in {
		if tool == nil {
			return nil, fmt.Errorf("an empty memory query tool")
		}
		types, err := memoryRecordTypesOf(tool.RecordTypes)
		if err != nil {
			return nil, err
		}
		selection, err := memorySelectionOf(tool.Selection)
		if err != nil {
			return nil, err
		}
		givenLevels := tool.EffortLevels.Value()
		levels := make([]memory.QueryEffortLevel, 0, len(givenLevels))
		for _, level := range givenLevels {
			if level == nil {
				return nil, fmt.Errorf("an empty effort level on the memory query tool %q", tool.ToolName)
			}
			levels = append(levels, memory.QueryEffortLevel{
				Level:       level.Level,
				TokenBudget: level.TokenBudget,
			})
		}
		held := memory.QueryTool{
			ToolName:     tool.ToolName,
			Description:  tool.Description,
			RecordTypes:  types,
			Selection:    selection,
			EffortLevels: levels,
		}
		if tool.TokenBudget.IsSet() && tool.TokenBudget.Value() != nil {
			held.TokenBudget = *tool.TokenBudget.Value()
		}
		out = append(out, held)
	}
	return out, nil
}

func memoryWriteToolsOf(in []*model.MemoryWriteToolInput) ([]memory.WriteTool, error) {
	out := make([]memory.WriteTool, 0, len(in))
	for _, tool := range in {
		if tool == nil {
			return nil, fmt.Errorf("an empty memory write tool")
		}
		givenMappings := tool.TagMappings.Value()
		mappings := make([]memory.TagMapping, 0, len(givenMappings))
		for _, mapping := range givenMappings {
			held, err := memoryTagMappingOf(mapping)
			if err != nil {
				return nil, err
			}
			mappings = append(mappings, held)
		}
		out = append(out, memory.WriteTool{
			ToolName:    tool.ToolName,
			Description: tool.Description,
			TagMappings: mappings,
		})
	}
	return out, nil
}

// memoryInteractionProfileParams turns what a caller gave into the profile to
// write.
func memoryInteractionProfileParams(in model.NewMemoryInteractionProfile) (*configuration.MemoryInteractionProfileCreateParams, error) {
	injections, err := memoryContextInjectionsOf(in.ContextInjections.Value())
	if err != nil {
		return nil, err
	}
	queryTools, err := memoryQueryToolsOf(in.QueryTools.Value())
	if err != nil {
		return nil, err
	}
	writeTools, err := memoryWriteToolsOf(in.WriteTools.Value())
	if err != nil {
		return nil, err
	}
	history, err := memoryConversationHistoryOf(in.ConversationHistory)
	if err != nil {
		return nil, err
	}
	return &configuration.MemoryInteractionProfileCreateParams{
		Name:                in.Name,
		Description:         OptOfOmittable(in.Description),
		ConversationHistory: history,
		ContextInjections:   injections,
		QueryTools:          queryTools,
		WriteTools:          writeTools,
		AllowExpansion:      in.AllowExpansion,
	}, nil
}
