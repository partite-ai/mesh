package rest

import (
	"database/sql"
	"log/slog"
	"net/http"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/optional"
)

type optionSet struct {
	ConversationTags    []*common.Tag `json:"conversation_tags"`
	RequestTags         []*conversation.Tag
	ExternalID          optional.Optional[string] `json:"external_id"`
	NotificationChannel optional.Optional[string] `json:"notification_channel"`
	Tracing             optional.Optional[bool]   `json:"tracingEnabled"`
}

func (a *optionSet) merge(req *http.Request, b *optionSet) (*optionSet, response) {
	if a == nil {
		return b, nil
	}
	if b == nil {
		return a, nil
	}

	convTagsA, convTagsB := a.ConversationTags, b.ConversationTags
	mergedConvTags := make([]*common.Tag, 0, len(convTagsA)+len(convTagsB))
	mergedConvTags = append(mergedConvTags, convTagsA...)
	mergedConvTags = append(mergedConvTags, convTagsB...)

	reqTagsA, reqTagsB := a.RequestTags, b.RequestTags
	mergedReqTags := make([]*conversation.Tag, 0, len(reqTagsA)+len(reqTagsB))
	mergedReqTags = append(mergedReqTags, reqTagsA...)
	mergedReqTags = append(mergedReqTags, reqTagsB...)

	mergedExternalID, resp := mergeOptional(req, a.ExternalID, b.ExternalID, "external ID")
	if resp != nil {
		return nil, resp
	}

	mergedNotificationChannel, resp := mergeOptional(req, a.NotificationChannel, b.NotificationChannel, "notification channel")
	if resp != nil {
		return nil, resp
	}

	mergedTracingEnabled, resp := mergeOptional(req, a.Tracing, b.Tracing, "tracing enabled")
	if resp != nil {
		return nil, resp
	}

	return &optionSet{
		ConversationTags:    mergedConvTags,
		RequestTags:         mergedReqTags,
		ExternalID:          mergedExternalID,
		NotificationChannel: mergedNotificationChannel,
		Tracing:             mergedTracingEnabled,
	}, nil
}

func (s *optionSet) conversationOptions(r *http.Request, channelQueries convdb.NotificationChannelQueries) ([]runtime.ConversationOption, response) {
	if s == nil {
		return nil, nil
	}

	var opts []runtime.ConversationOption

	if s.ExternalID.HasValue() {
		if problem := externalIDProblem(s.ExternalID.Value()); problem != "" {
			return nil, &parameterErrorResponse{"external_id", "external_id " + problem}
		}
		opts = append(opts, runtime.WithExternalID(s.ExternalID.Value()))
	}

	if len(s.ConversationTags) > 0 {
		opts = append(opts, runtime.WithTags(s.ConversationTags))
	}

	if s.NotificationChannel.HasValue() {
		ch, err := channelQueries.GetNotificationChannelByExternalID(r.Context(), s.NotificationChannel.Value())
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				log.LogAttrs(r.Context(), slog.LevelInfo, "notification channel not found", slog.String("notification_channel_id", s.NotificationChannel.Value()))
				return nil, &parameterErrorResponse{headerNotificationChannel, "notification channel not found"}
			}
			log.LogAttrs(r.Context(), slog.LevelError, "error reading notification channel", slog.Any("error", err))
			return nil, &errorResponse{err: errors.Enhanced(err).WithUserMessage("error reading notification channel")}
		}
		opts = append(opts, runtime.WithNotificationChannel(ch.ID))
	}

	if s.Tracing.HasValue() && !s.Tracing.Value() {
		opts = append(opts, runtime.WithTracingDisabled())
	}

	return opts, nil
}

func (s *optionSet) requestOptions(req *http.Request) ([]conversation.RequestOption, response) {
	var opts []conversation.RequestOption

	if len(s.RequestTags) > 0 {
		opts = append(opts, conversation.WithRequestTags(s.RequestTags))
	}

	return opts, nil
}

func mergeOptional[T comparable](req *http.Request, a, b optional.Optional[T], typ string) (optional.Optional[T], response) {
	var merged optional.Optional[T]
	switch {
	case !b.HasValue():
		merged = a
	case !a.HasValue():
		merged = b
	case a.Value() == b.Value():
		merged = a
	default:
		err := errors.Enhanced(errors.New("conflicting " + typ)).WithCategory(errors.ErrorCategoryValidation).WithUserMessage(typ + " is specified multiple times with different values")
		log.LogAttrs(req.Context(), slog.LevelError, "error reading "+typ, slog.Any("error", err))
		return merged, &errorResponse{err: err}
	}

	return merged, nil
}
