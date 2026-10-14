package rest

import (
	"fmt"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/tagheader"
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
	// headerConversationTracing is whether a new conversation is traced:
	// "true" or "false". A conversation is traced when the header is absent.
	headerConversationTracing = "Partite-Conversation-Tracing"
)

const (
	maxExternalIDBytes          = 255
	maxNotificationChannelBytes = 255
)

type headerError struct {
	Header  string
	Message string
}

func (e *headerError) Error() string {
	return e.Header + ": " + e.Message
}

// optionSetFromHeaders reads the conversation/request headers (external ID, conversation tags, request tags, notification channel, and tracing).
func optionSetFromHeaders(r *http.Request) (*optionSet, response) {
	var os optionSet

	externalID, herr := externalIDHeader(r.Header)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	os.ExternalID = externalID

	convTags, herr := tagsHeader(r.Header, headerConversationTags)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	os.ConversationTags = convTags

	channelID, herr := notificationChannelHeader(r.Header)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	os.NotificationChannel = channelID

	tracingEnabled, herr := tracingHeader(r.Header)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	os.Tracing = tracingEnabled

	reqTags, herr := tagsHeader(r.Header, headerRequestTags)
	if herr != nil {
		log.LogAttrs(r.Context(), slog.LevelInfo, "invalid header", slog.String("header", herr.Header), slog.String("error", herr.Message))
		return nil, &parameterErrorResponse{herr.Header, herr.Message}
	}
	for _, t := range reqTags {
		os.RequestTags = append(os.RequestTags, &conversation.Tag{
			Name:  t.Name,
			Value: t.Value,
		})
	}
	return &os, nil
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
	if problem := externalIDProblem(externalID); problem != "" {
		return none, &headerError{headerConversationExternalID, problem}
	}
	return optional.Of(externalID), nil
}

// externalIDProblem says what is wrong with an external ID, or nothing when
// it is fine. A header and a body field are held to the same rules.
func externalIDProblem(externalID string) string {
	if len(externalID) == 0 || len(externalID) > maxExternalIDBytes {
		return fmt.Sprintf("must be 1 to %d bytes", maxExternalIDBytes)
	}
	if !utf8.ValidString(externalID) {
		return "must be valid UTF-8"
	}
	return ""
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

// tracingHeader reads the Partite-Conversation-Tracing header. It returns true
// when the header is absent.
func tracingHeader(h http.Header) (optional.Optional[bool], *headerError) {
	values := h.Values(headerConversationTracing)
	if len(values) == 0 {
		return optional.Optional[bool]{}, nil
	}
	if len(values) > 1 {
		return optional.Optional[bool]{}, &headerError{headerConversationTracing, "must be specified once"}
	}
	switch values[0] {
	case "true":
		return optional.Of(true), nil
	case "false":
		return optional.Of(false), nil
	}
	return optional.Optional[bool]{}, &headerError{headerConversationTracing, `must be "true" or "false"`}
}

// tagsHeader reads a tags header with [tagheader.Parse].
func tagsHeader(h http.Header, name string) ([]*common.Tag, *headerError) {
	tags, err := tagheader.Parse(h, name)
	if err != nil {
		return nil, &headerError{name, err.Error()}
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
