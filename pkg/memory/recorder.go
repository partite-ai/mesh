package memory

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mnemonic"
)

type recorder struct {
	service *Service
}

var _ conversation.Recorder = (*recorder)(nil)

func (r *recorder) RecordTurn(ctx context.Context, turn conversation.Turn) error {
	// The configuration is read in the caller's transaction, because the mesh
	// and its memory store are in the same database as the conversation.
	store, err := r.service.config.StoreForMesh(ctx, turn.MeshID)
	if err != nil {
		return fmt.Errorf("memory: read the memory store of mesh %s: %w", turn.MeshID, err)
	}
	if store == nil || !store.IngestConversations {
		return nil
	}

	content, err := serializable.AppendRawJSON(nil, turn.Content)
	if err != nil {
		return fmt.Errorf("memory: read the content of a turn: %w", err)
	}

	return r.ingest(ctx, store, turn, content)
}

// ingest writes one turn into one memory store.
func (r *recorder) ingest(
	ctx context.Context,
	store *Store,
	turn conversation.Turn,
	content []byte,
) error {
	partition := mnemonic.Partition(store.ID)
	in := mnemonic.DocumentInput{
		ExternalID:   turn.ExternalID,
		Format:       mnemonic.FormatJSON,
		MediaType:    "application/json",
		Indexing:     store.indexing(),
		Time:         turn.At,
		Tags:         mnemonicDocumentTags(turn.Tags),
		Conversation: mnemonic.ConversationID(turn.ConversationID),
		Sequence:     turn.Sequence,
		Speaker:      mnemonicSpeaker(store, turn),
	}

	_, err := r.service.engine.Ingest(ctx, partition, in, bytes.NewReader(content))
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mnemonic.ErrDuplicateExternalID):
		// The turn was recorded before. A conversation write that was rolled
		// back after this ran is picked up on the next run.
		return nil
	default:
		return fmt.Errorf("memory: record a turn in store %s: %w", string(store.ID), err)
	}
}

// indexingOf says how the chunks of a conversation document can be found.
//
// A store that indexes its messages adds them to the word index and gives them
// an embedding, so a recall can find a turn by its words or its meaning. A
// store that does not index them still keeps the chunks and still extracts from
// them; it saves the index entry and the embedding call.
func (s *Store) indexing() mnemonic.Indexing {
	if s.IndexConversationMessages {
		return mnemonic.IndexAll
	}
	return mnemonic.IndexNone
}

// mnemonicSpeaker says who produced a turn.
//
// The agent has no name: its role is what marks the turns it produced. Anyone
// else is named by the value of the store's user-name tag, and when the store
// has no such key, or the turn no such tag, that speaker has no name either.
//
// Tags are a list of pairs, so a turn can have that key more than once. The
// first value is the name, because one document has one speaker.
func mnemonicSpeaker(store *Store, turn conversation.Turn) *mnemonic.Speaker {
	if turn.Role == conversation.SpeakerRoleAgent {
		return &mnemonic.Speaker{Role: mnemonic.SpeakerAgent}
	}
	speaker := &mnemonic.Speaker{Role: mnemonic.SpeakerExternal}
	if key := store.UserNameTagKey; key != "" {
		for _, tag := range turn.Tags {
			if tag != nil && tag.Name == key {
				speaker.Name = tag.Value
				break
			}
		}
	}
	return speaker
}

// mnemonicDocumentTags turns the tags of a conversation and of its request into the tags
// of a document.
func mnemonicDocumentTags(tags []*conversation.Tag) []mnemonic.Tag {
	out := make([]mnemonic.Tag, 0, len(tags))
	for _, tag := range tags {
		if tag == nil {
			continue
		}
		out = append(out, mnemonic.Tag{Key: tag.Name, Value: tag.Value})
	}
	return out
}
