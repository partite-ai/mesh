package agent

import (
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
)

// The names that a binding of an agent reads.
const (
	// VarRequestTags are the tags of the request that is being answered, and
	// VarConversationTags the tags of the conversation it belongs to.
	VarRequestTags      = "request_tags"
	VarConversationTags = "conversation_tags"

	// VarTags are the two together, the conversation first, with a pair that
	// appears in both read one time.
	VarTags = "tags"
)

// tagVariables resolves the names above for the bindings that an agent
// evaluates, such as whether one of its tools is enabled.
//
// Each one reads as a map of a name to the values held under it. A name holds
// more than one value, because a conversation tagged team:engineering and a
// request tagged team:ui carry both, so every name reads as a list however many
// values it has: an expression asks `"ui" in tags["team"]` rather than
// `tags["team"] == "ui"`.
//
// A name that no tag holds reads as an empty list, so an expression over a tag
// that is absent is false rather than an error.
type tagVariables struct {
	request      map[string][]string
	conversation map[string][]string
	merged       map[string][]string
}

// newTagVariables reads the tags of a request and of its conversation into the
// three names that a binding resolves.
func newTagVariables(conversationTags, requestTags []*conversation.Tag) tagVariables {
	return tagVariables{
		request:      tagMap(requestTags),
		conversation: tagMap(conversationTags),
		merged:       tagMap(conversation.MergeTags(conversationTags, requestTags)),
	}
}

// tagMap reads a list of tags as the values held under each name, in the order
// they were given.
func tagMap(tags []*conversation.Tag) map[string][]string {
	out := make(map[string][]string, len(tags))
	for _, tag := range tags {
		if tag == nil {
			continue
		}
		out[tag.Name] = append(out[tag.Name], tag.Value)
	}
	return out
}

// Variable resolves one of the names above, and reports false for any other.
//
// A name it resolves is always a map, so an expression over a set of tags that
// is empty reads the same way as one over a set that is not.
func (v tagVariables) Variable(name string) (any, bool) {
	switch name {
	case VarRequestTags:
		return v.request, true
	case VarConversationTags:
		return v.conversation, true
	case VarTags:
		return v.merged, true
	}
	return nil, false
}
