package conversation

import (
	"context"
	"database/sql"
	"errors"

	"github.com/partite-ai/modelg"
)

func (q ConversationRequestAttachmentQueries) GetConversationRequestAttachment(ctx context.Context, requestID ConversationRequestID, attachmentID string) (*ConversationRequestAttachment, error) {
	result, err := q.getConversationRequestAttachmentForUpdate(ctx, requestID, attachmentID, LockModeNone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (q ConversationRequestAttachmentQueries) GetConversationRequestAttachmentForUpdate(ctx context.Context, requestID ConversationRequestID, attachmentID string) (*ConversationRequestAttachment, error) {
	db := q.getDb()

	var lockMode LockMode
	if _, ok := modelg.Unwrap[*modelg.PgxDB](db); ok {
		lockMode = LockModeForUpdate
	}

	result, err := q.getConversationRequestAttachmentForUpdate(ctx, requestID, attachmentID, lockMode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}
