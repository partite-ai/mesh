package conversation

import (
	"context"
	"time"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// A SpeakerRole says who produced a turn.
type SpeakerRole string

const (
	// SpeakerRoleAgent marks a turn that the mesh produced.
	SpeakerRoleAgent SpeakerRole = "agent"

	// SpeakerRoleUser marks a turn that the participant produced.
	SpeakerRoleUser SpeakerRole = "user"
)

// RequestTurnExternalID is the name the turn of one request is recorded under.
//
// A recorder keeps each turn under a name of its own, so something that needs
// to find the turn of a request builds that name the same way. Memory reads it
// to leave the request an agent is answering out of the conversation it is
// given to read.
func RequestTurnExternalID(id RequestID) string {
	return "request:" + string(id)
}

// A Turn is one thing said in a conversation: what was said, who said it, and
// where it sits in the conversation.
type Turn struct {
	// ConversationID is the conversation this turn belongs to, and MeshID is
	// the mesh that conversation runs on.
	ConversationID string
	MeshID         string

	// ExternalID names this turn in the conversation store. A recorder that is
	// given one turn twice keeps one copy of it, and this is what it reads to
	// tell that a turn arrived before.
	ExternalID string

	Role SpeakerRole

	// Tags are the tags of the conversation and of the request, together, with
	// an exact duplicate dropped. Tags are a list of pairs and not a map, so a
	// key holds more than one value.
	Tags []*Tag

	// Content is what was said.
	Content serializable.Value

	// At is when it was said, and Sequence is the place of this turn in its
	// conversation. The turns of one conversation are numbered from one, and
	// the turn after the one numbered 1 is numbered 2.
	At       time.Time
	Sequence int64
}

// A Recorder is told about each turn of a conversation as it is written. It is
// how something outside the conversation, such as memory, keeps a copy.
//
// It is called in the write of the turn, so a recorder that fails fails that
// write. A recorder whose records live in the database that holds the
// conversation writes them in the same transaction. One whose records live
// elsewhere cannot, so a write that is rolled back after a recorder ran leaves
// the record behind; the external identity of a turn is what keeps the retry
// from writing it twice.
//
// An implementation is safe to call from several goroutines at once.
type Recorder interface {
	RecordTurn(ctx context.Context, turn Turn) error
}

// Recorders returns a recorder that calls each of the ones given, in order. It
// returns nil where none are given, which is what a conversation with nothing
// to record holds.
func Recorders(recorders ...Recorder) Recorder {
	held := make([]Recorder, 0, len(recorders))
	for _, r := range recorders {
		if r != nil {
			held = append(held, r)
		}
	}
	if len(held) == 0 {
		return nil
	}
	if len(held) == 1 {
		return held[0]
	}
	return recorderList(held)
}

type recorderList []Recorder

func (l recorderList) RecordTurn(ctx context.Context, turn Turn) error {
	for _, r := range l {
		if err := r.RecordTurn(ctx, turn); err != nil {
			return err
		}
	}
	return nil
}
