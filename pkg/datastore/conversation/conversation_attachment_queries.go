package conversation

import (
	"context"
	"database/sql"
	"errors"

	"github.com/partite-ai/modelg"
)

func (q ConversationAttachmentQueries) GetConversationAttachment(ctx context.Context, conversationID ConversationID, attachmentID string) (*ConversationAttachment, error) {
	result, err := q.getConversationAttachmentForUpdate(ctx, conversationID, attachmentID, LockModeNone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (q ConversationAttachmentQueries) GetConversationAttachmentForUpdate(ctx context.Context, conversationID ConversationID, attachmentID string) (*ConversationAttachment, error) {
	db := q.getDb()

	var lockMode LockMode
	if _, ok := modelg.Unwrap[*modelg.PgxDB](db); ok {
		lockMode = LockModeForUpdate
	}

	result, err := q.getConversationAttachmentForUpdate(ctx, conversationID, attachmentID, lockMode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}
