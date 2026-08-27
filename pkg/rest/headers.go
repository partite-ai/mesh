package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"unicode/utf8"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

// Request headers that carry the creation attributes of conversations and
// requests.
const (
	// headerConversationExternalID is the immutable, client-chosen external ID of a new conversation.
	headerConversationExternalID = "Partite-Conversation-External-Id"
	// headerConversationTags is the tags of a new conversation.
	headerConversationTags = "Partite-Conversation-Tags"
	// headerRequestTags is the tags of a new request.
	headerRequestTags = "Partite-Request-Tags"
)

const (
	maxHeaderBytes     = 8 * 1024
	maxExternalIDBytes = 255
	maxTagNameBytes    = 255
	maxTagValueBytes   = 4 * 1024
	maxTagsPerSet      = 32
)

type headerError struct {
	Header  string
	Message string
}

func (e *headerError) Error() string {
	return e.Header + ": " + e.Message
}

// ExternalIDHeader reads the Partite-Conversation-External-Id header: its raw
// value is the external ID. It returns no value when the header is absent.
func ExternalIDHeader(h http.Header) (optional.Optional[string], *headerError) {
	none := optional.Uninitialized[string]()
	values := h.Values(headerConversationExternalID)
	if len(values) == 0 {
		return none, nil
	}
	if len(values) > 1 {
		return none, &headerError{headerConversationExternalID, "must be specified once"}
	}
	externalID := values[0]
	if len(externalID) == 0 || len(externalID) > maxExternalIDBytes {
		return none, &headerError{headerConversationExternalID, fmt.Sprintf("must be 1 to %d bytes", maxExternalIDBytes)}
	}
	if !utf8.ValidString(externalID) {
		return none, &headerError{headerConversationExternalID, "must be valid UTF-8"}
	}
	return optional.Of(externalID), nil
}

func ConversationTagsHeader(h http.Header) ([]*common.Tag, *headerError) {
	return tagsHeader(h, headerConversationTags)
}

func RequestTagsHeader(h http.Header) ([]*common.Tag, *headerError) {
	return tagsHeader(h, headerRequestTags)
}

// tagsHeader reads a tags header: a JSON array of {"name", "value"} objects
// with unique names. It returns nil when the header is absent and the tags in
// header order otherwise.
func tagsHeader(h http.Header, name string) ([]*common.Tag, *headerError) {
	values := h.Values(name)
	if len(values) == 0 {
		return nil, nil
	}
	if len(values) > 1 {
		return nil, &headerError{name, "must be specified once"}
	}
	raw := values[0]
	if len(raw) > maxHeaderBytes {
		return nil, &headerError{name, fmt.Sprintf("must be at most %d bytes", maxHeaderBytes)}
	}
	var tags []*common.Tag
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil, &headerError{name, `must be a JSON array of {"name", "value"} objects`}
	}
	if len(tags) > maxTagsPerSet {
		return nil, &headerError{name, fmt.Sprintf("must have at most %d tags", maxTagsPerSet)}
	}
	seen := make(map[string]bool, len(tags))
	for i, tag := range tags {
		if tag == nil {
			return nil, &headerError{name, fmt.Sprintf("element %d must be an object", i)}
		}
		if len(tag.Name) == 0 || len(tag.Name) > maxTagNameBytes {
			return nil, &headerError{name, fmt.Sprintf("tag names must be 1 to %d bytes", maxTagNameBytes)}
		}
		if len(tag.Value) > maxTagValueBytes {
			return nil, &headerError{name, fmt.Sprintf("tag %q must have a value of at most %d bytes", tag.Name, maxTagValueBytes)}
		}
		if seen[tag.Name] {
			return nil, &headerError{name, fmt.Sprintf("tag %q is specified more than once", tag.Name)}
		}
		seen[tag.Name] = true
	}
	return tags, nil
}
