package memory

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mnemonic"
)

// A RecordType names one of the kinds of record that a memory
// interaction reads.
type RecordType string

const (
	RecordTypeChunk       RecordType = "chunk"
	RecordTypeFact        RecordType = "fact"
	RecordTypeObservation RecordType = "observation"
)

// A SelectionKind is how an interaction narrows the memory it reads.
type SelectionKind int

const (
	// SelectionKindAll reads every record of the attached memory stores.
	SelectionKindAll SelectionKind = iota + 1

	// SelectionKindTags reads the records that carry the tags the
	// selection maps.
	SelectionKindTags
)

// A TagSourceKind is where the value of one selection tag comes from.
type TagSourceKind int

const (
	// TagSourceKindFixed uses the value in the configuration.
	TagSourceKindFixed TagSourceKind = iota + 1

	// TagSourceKindRequestTag uses every value the request and its
	// conversation have under the key it reads.
	TagSourceKindRequestTag
)

// A SelectionTag maps one tag of a request onto one tag of a memory
// store. The two keys are separate, because a scope selects by one key and
// tags what it produces with another.
type SelectionTag struct {
	Source TagSourceKind `json:"source"`

	// TagKey is the key this queries the store by.
	TagKey string `json:"tagKey"`

	// TagValue is what a fixed tag queries by.
	TagValue string `json:"tagValue,omitempty"`

	// RequestTagKey is the request tag to read the value from. An empty one
	// reads the request under TagKey.
	RequestTagKey string `json:"requestTagKey,omitempty"`
}

// From is the key of the request tag that this mapping reads.
func (t SelectionTag) From() string {
	if t.RequestTagKey != "" {
		return t.RequestTagKey
	}
	return t.TagKey
}

// A Selection is what narrows the memory that one interaction reads.
type Selection struct {
	Kind SelectionKind `json:"kind"`

	// Tags narrow the read. A record matches when it has every key of the
	// selection with any of that key's values. A selection that produces no
	// key at all reads nothing.
	Tags []SelectionTag `json:"tags,omitempty"`
}

// A QuerySourceKind is where the text of a search comes from.
type QuerySourceKind int

const (
	// QuerySourceKindFixed searches for the text in the configuration.
	QuerySourceKindFixed QuerySourceKind = iota + 1

	// QuerySourceKindDerived searches for text taken from the request the
	// agent is answering.
	QuerySourceKindDerived
)

// A QuerySource is the text that an injection searches memory for.
type QuerySource struct {
	Kind QuerySourceKind `json:"kind"`

	// Text is required for a fixed query and empty for a derived one.
	Text string `json:"text,omitempty"`
}

// A HistorySelectionKind is which turns of a conversation the budget
// keeps, when it cannot keep them all.
type HistorySelectionKind int

const (
	// HistorySelectionKindRecent keeps the newest turns, in an unbroken
	// run back from the end of the conversation.
	HistorySelectionKindRecent HistorySelectionKind = iota + 1

	// HistorySelectionKindRelevant keeps the turns that answer the
	// request best, wherever they were said. The prompt marks where the
	// stretches it left out fall.
	HistorySelectionKindRelevant
)

// A ConversationHistoryInjection puts the conversation so far in the prompt.
type ConversationHistoryInjection struct {
	TokenBudget int `json:"tokenBudget"`

	// Selection defaults to HistorySelectionKindRecent.
	Selection HistorySelectionKind `json:"selection,omitempty"`

	// Query is what a relevant selection searches the conversation for. A
	// recent selection does not use it.
	Query QuerySource `json:"query,omitzero"`
}

// A ContextInjection puts memory in an agent's prompt, with no tool
// call to fetch it.
type ContextInjection struct {
	// Name identifies this injection to a person. It is not put in the prompt.
	Name string `json:"name"`

	// Description is written above the records, for the agent to read. Without
	// one, only the records are written.
	Description string `json:"description,omitempty"`

	TokenBudget int `json:"tokenBudget"`

	// RecordTypes are the kinds of record to inject. At least one is required.
	RecordTypes []RecordType `json:"recordTypes"`

	Selection Selection   `json:"selection"`
	Query     QuerySource `json:"query"`
}

// A QueryEffortLevel is one amount of memory a query tool can be asked for.
type QueryEffortLevel struct {
	// Level is what the model names this amount, such as "quick" or "deep". It
	// is unique within a tool.
	Level       string `json:"level"`
	TokenBudget int    `json:"tokenBudget"`
}

// A QueryTool is a tool that an agent calls to search memory itself.
type QueryTool struct {
	// ToolName is what the agent calls, and Description says when to call it.
	ToolName    string `json:"toolName"`
	Description string `json:"description"`

	// RecordTypes are the kinds of record this tool returns. At least one is
	// required.
	RecordTypes []RecordType `json:"recordTypes"`

	Selection Selection `json:"selection"`

	// Set a TokenBudget or a set of EffortLevels, not both. With levels, the
	// tool has a parameter saying which level to use.
	TokenBudget  int                `json:"tokenBudget,omitempty"`
	EffortLevels []QueryEffortLevel `json:"effortLevels,omitempty"`
}

// A TagMappingKind is where a mapping gets its tags.
type TagMappingKind int

const (
	// TagMappingKindAllFromRequest copies every tag of the request and of its
	// conversation.
	TagMappingKindAllFromRequest TagMappingKind = iota + 1

	// TagMappingKindKeysFromRequest copies the tags of the request and of its
	// conversation with the keys the mapping lists.
	TagMappingKindKeysFromRequest

	// TagMappingKindFixed adds one tag from the configuration.
	TagMappingKindFixed
)

// A TagMapping is one rule for tagging a memory that an agent writes.
// The tags decide which scopes process it, so a write tool with no mappings
// writes a memory that no scope reads.
type TagMapping struct {
	Kind TagMappingKind `json:"kind"`

	// Keys are the tag keys to copy from the request and its conversation. At
	// least one is required when the mapping copies listed keys.
	Keys []string `json:"keys,omitempty"`

	// TagKey and TagValue are the tag a fixed mapping adds.
	TagKey   string `json:"tagKey,omitempty"`
	TagValue string `json:"tagValue,omitempty"`
}

// A WriteTool is a tool that an agent calls to write a memory.
type WriteTool struct {
	// ToolName is what the agent calls, and Description says when to call it.
	ToolName    string `json:"toolName"`
	Description string `json:"description"`

	// TagMappings apply in the order given, and a later one replaces the value
	// of a key that an earlier one set.
	TagMappings []TagMapping `json:"tagMappings"`
}

// tagMatches are the tag matches that narrow one read of memory, and whether
// the read happens at all. A selection that reads a request tag reads the tags
// of the request and of its conversation together, and runs only if one of
// them has that key.
func (selection Selection) tagMatches(convo conversation.Conversation, request conversation.Request) ([]mnemonic.TagMatch, bool) {
	var conversationTags, requestTags []*conversation.Tag
	if convo != nil {
		conversationTags = convo.Tags()
	}
	if request != nil {
		requestTags = request.Tags()
	}
	return selection.tagMatchesOf(conversation.MergeTags(conversationTags, requestTags))
}

// tagMatchesOf is tagMatches for tags that have already been read: the
// conversation's and the request's together.
//
// Each mapping becomes one match: the key to query the store by, and the values
// to accept. The values within a match are alternatives and a record must match
// every mapping, so a request tagged team:engineering and team:ui under one
// mapping reads either team, while two mappings read the records with both
// keys.
//
// A mapping that reads the request and finds no tag with its key is dropped,
// and a selection left with no matches does not run: narrowing to what the
// request names never falls back to reading everything.
func (selection Selection) tagMatchesOf(requestTags []*conversation.Tag) ([]mnemonic.TagMatch, bool) {
	if selection.Kind != SelectionKindTags {
		// Every record of the store.
		return nil, true
	}
	var matches []mnemonic.TagMatch
	for _, mapping := range selection.Tags {
		if mapping.Source == TagSourceKindFixed {
			matches = append(matches, mnemonic.MatchTag(mapping.TagKey, mapping.TagValue))
			continue
		}
		from := mapping.From()
		var values []string
		for _, tag := range requestTags {
			if tag != nil && tag.Name == from {
				values = append(values, tag.Value)
			}
		}
		if len(values) == 0 {
			continue
		}
		matches = append(matches, mnemonic.MatchTag(mapping.TagKey, values...))
	}
	return matches, len(matches) > 0
}

// queryText is what one injection searches for: either fixed text from the
// configuration, or the input the agent was entered with.
//
// The input is used as stored, which is JSON. Both the word search and the
// meaning search treat it as text, and the JSON punctuation counts for almost
// nothing against the words inside.
func (source QuerySource) text(input serializable.Value) (string, error) {
	if source.Kind != QuerySourceKindDerived {
		return source.Text, nil
	}
	if input == nil {
		return "", nil
	}
	text, err := serializable.AppendJSON(nil, input)
	if err != nil {
		return "", fmt.Errorf("memory: read the input of a turn: %w", err)
	}
	return string(text), nil
}

// recordTypes are the kinds of record one injection asks for.
func mnemonicRecordTypes(kinds []RecordType) ([]mnemonic.RecordType, error) {
	out := make([]mnemonic.RecordType, 0, len(kinds))
	for _, kind := range kinds {
		switch kind {
		case RecordTypeChunk:
			out = append(out, mnemonic.RecordChunk)
		case RecordTypeFact:
			out = append(out, mnemonic.RecordFact)
		case RecordTypeObservation:
			out = append(out, mnemonic.RecordObservation)
		default:
			return nil, fmt.Errorf("%q is not a kind of record", kind)
		}
	}
	return out, nil
}

// requestTagKeys names the request tags a selection reads, for an error message
// saying which one the request is missing.
func (selection Selection) requestTagKeys() string {
	var out []string
	for _, mapping := range selection.Tags {
		if mapping.Source == TagSourceKindRequestTag {
			out = append(out, strconv.Quote(mapping.From()))
		}
	}
	return strings.Join(out, " or ")
}

// readsTheRequest reports whether a selection reads a request tag, which is
// what makes a call look up the request it came from.
func (selection Selection) readsRequest() bool {
	for _, mapping := range selection.Tags {
		if mapping.Source == TagSourceKindRequestTag {
			return true
		}
	}
	return false
}

// tags are the tags that one mapping applies, given the tags of the request
// and of its conversation together.
func (mapping TagMapping) tags(mergedTags []*conversation.Tag) []mnemonic.Tag {
	switch mapping.Kind {
	case TagMappingKindFixed:
		return []mnemonic.Tag{{Key: mapping.TagKey, Value: mapping.TagValue}}
	case TagMappingKindKeysFromRequest:
		var out []mnemonic.Tag
		for _, tag := range mergedTags {
			if tag == nil {
				continue
			}
			for _, key := range mapping.Keys {
				if tag.Name == key {
					out = append(out, mnemonic.Tag{Key: tag.Name, Value: tag.Value})
					break
				}
			}
		}
		return out
	case TagMappingKindAllFromRequest:
		out := make([]mnemonic.Tag, 0, len(mergedTags))
		for _, tag := range mergedTags {
			if tag == nil {
				continue
			}
			out = append(out, mnemonic.Tag{Key: tag.Name, Value: tag.Value})
		}
		return out
	default:
		return nil
	}
}

// readsRequest reports whether any of a tool's mappings copies from the
// request and its conversation, which decides whether their tags are read at
// all.
func (tool WriteTool) readsRequest() bool {
	for _, mapping := range tool.TagMappings {
		switch mapping.Kind {
		case TagMappingKindAllFromRequest,
			TagMappingKindKeysFromRequest:
			return true
		}
	}
	return false
}

// removeKey drops every tag with one key from the tags applied so far.
func tagsWithoutKey(tags []mnemonic.Tag, key string) []mnemonic.Tag {
	out := tags[:0]
	for _, tag := range tags {
		if tag.Key != key {
			out = append(out, tag)
		}
	}
	return out
}

// tagsFor are the tags this tool puts on what it writes.
//
// The mappings apply in order, and a later one replaces every tag of a key an
// earlier one set. A key can have several values, so a mapping that brings two
// values for one key applies both.
func (tool WriteTool) tagsFor(mergedTags []*conversation.Tag) []mnemonic.Tag {
	var out []mnemonic.Tag
	for _, mapping := range tool.TagMappings {
		applied := mapping.tags(mergedTags)
		for _, tag := range applied {
			out = tagsWithoutKey(out, tag.Key)
		}
		out = append(out, applied...)
	}
	return out
}
