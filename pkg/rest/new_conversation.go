package rest

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/optional"
)

// newConversationSettings are what a caller may set on a new conversation:
// in the body of POST /conversations, or in headers over MCP and AG-UI.
type newConversationSettings struct {
	ExternalID          optional.Optional[string] `json:"external_id"`
	Tags                []*common.Tag             `json:"tags"`
	NotificationChannel optional.Optional[string] `json:"notification_channel"`
	Tracing             optional.Optional[bool]   `json:"tracing"`
}

// options turns the settings into options of a new conversation.
// channelParam names the input the notification channel came from, for the
// problem when the channel does not exist.
func (s *newConversationSettings) options(ctx context.Context, channelQueries convdb.NotificationChannelQueries, channelParam string) ([]runtime.ConversationOption, response) {
	var opts []runtime.ConversationOption

	if s.ExternalID.HasValue() {
		if problem := externalIDProblem(s.ExternalID.Value()); problem != "" {
			return nil, &parameterErrorResponse{"external_id", "external_id " + problem}
		}
		opts = append(opts, runtime.WithExternalID(s.ExternalID.Value()))
	}

	if err := common.CheckTags(s.Tags); err != nil {
		return nil, &parameterErrorResponse{"tags", "tags " + err.Error()}
	}
	if len(s.Tags) > 0 {
		opts = append(opts, runtime.WithTags(s.Tags))
	}

	if s.NotificationChannel.HasValue() {
		ch, err := channelQueries.GetNotificationChannelByExternalID(ctx, s.NotificationChannel.Value())
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				log.LogAttrs(ctx, slog.LevelInfo, "notification channel not found", slog.String("notification_channel_id", s.NotificationChannel.Value()))
				return nil, &parameterErrorResponse{channelParam, "notification channel not found"}
			}
			log.LogAttrs(ctx, slog.LevelError, "error reading notification channel", slog.Any("error", err))
			return nil, &errorResponse{err: errors.Enhanced(err).WithUserMessage("error reading notification channel")}
		}
		opts = append(opts, runtime.WithNotificationChannel(ch.ID))
	}

	if s.Tracing.HasValue() && !s.Tracing.Value() {
		opts = append(opts, runtime.WithTracingDisabled())
	}

	return opts, nil
}
