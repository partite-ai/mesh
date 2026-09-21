package rest

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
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
	// headerNotificationChannel is the notification channel of a new conversation.
	headerNotificationChannel = "Partite-Notification-Channel"
)

const (
	maxHeaderBytes              = 8 * 1024
	maxExternalIDBytes          = 255
	maxNotificationChannelBytes = 255
	maxTagNameBytes             = 255
	maxTagValueBytes            = 4 * 1024
	maxTagsPerSet               = 32
)

type headerError struct {
	Header  string
	Message string
}

func (e *headerError) Error() string {
	return e.Header + ": " + e.Message
}

// ConversationOptionsFromHeaders reads the conversation creation headers (external ID, conversation tags, and notification channel).
// It resolves the notification channel header to the internal channel id.
func ConversationOptionsFromHeaders(r *http.Request, channelQueries convdb.NotificationChannelQueries) ([]runtime.ConversationOption, response) {
	var opts []runtime.ConversationOption

	externalID, herr := externalIDHeader(r.Header)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	if externalID.HasValue() {
		opts = append(opts, runtime.WithExternalID(externalID.Value()))
	}

	tags, herr := tagsHeader(r.Header, headerConversationTags)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	if len(tags) > 0 {
		opts = append(opts, runtime.WithTags(tags))
	}

	channelID, herr := notificationChannelHeader(r.Header)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	if channelID.HasValue() {
		ch, err := channelQueries.GetNotificationChannelByExternalID(r.Context(), channelID.Value())
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				log.LogAttrs(r.Context(), slog.LevelInfo, "notification channel not found", slog.String("notification_channel_id", channelID.Value()))
				return nil, &parameterErrorResponse{headerNotificationChannel, "notification channel not found"}
			}
			log.LogAttrs(r.Context(), slog.LevelError, "error reading notification channel", slog.Any("error", err))
			return nil, &errorResponse{err: errors.Enhanced(err).WithUserMessage("error reading notification channel")}
		}
		opts = append(opts, runtime.WithNotificationChannel(ch.ID))
	}

	return opts, nil
}

// RequestOptionsFromHeaders reads the request creation header (request tags).
func RequestOptionsFromHeaders(r *http.Request) ([]conversation.RequestOption, response) {
	tags, herr := tagsHeader(r.Header, headerRequestTags)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	if len(tags) == 0 {
		return nil, nil
	}
	return []conversation.RequestOption{conversation.WithRequestTags(commonToConversationTags(tags))}, nil
}

// externalIDHeader reads the Partite-Conversation-External-Id header: its raw
// value is the external ID. It returns no value when the header is absent.
func externalIDHeader(h http.Header) (optional.Optional[string], *headerError) {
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

// notificationChannelHeader reads the Partite-Notification-Channel header: its
// raw value is the channel id. It returns no value when the header is absent.
func notificationChannelHeader(h http.Header) (optional.Optional[string], *headerError) {
	none := optional.Uninitialized[string]()
	values := h.Values(headerNotificationChannel)
	if len(values) == 0 {
		return none, nil
	}
	if len(values) > 1 {
		return none, &headerError{headerNotificationChannel, "must be specified once"}
	}
	channelID := values[0]
	if len(channelID) == 0 || len(channelID) > maxNotificationChannelBytes {
		return none, &headerError{headerNotificationChannel, fmt.Sprintf("must be 1 to %d bytes", maxNotificationChannelBytes)}
	}
	if !utf8.ValidString(channelID) {
		return none, &headerError{headerNotificationChannel, "must be valid UTF-8"}
	}
	return optional.Of(channelID), nil
}

// tagsHeader reads a tags header: a JSON array of {"name", "value"} objects. It returns nil when
// the header is absent and the tags in header order otherwise.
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
	}
	return tags, nil
}

func commonToConversationTags(in []*common.Tag) []*conversation.Tag {
	if in == nil {
		return nil
	}
	out := make([]*conversation.Tag, 0, len(in))
	for _, tag := range in {
		if tag == nil {
			continue
		}
		out = append(out, &conversation.Tag{Name: tag.Name, Value: tag.Value})
	}
	return out
}
