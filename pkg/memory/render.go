package memory

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mnemonic"
)

// modelConversationTurns is what was said in a conversation, for an agent's prompt.
// Each provider writes the turns in the shape its model reads best, so this
// decides what is included and not how it is written.
//
// The turns are oldest first, each one saying where it sits in the
// conversation, who said it and when. The content is what was stored, which is
// JSON.
//
// The turn that the agent is answering is among them. An agent is not always
// the one that was spoken to: a sub-agent reads a conversation it has no other
// sight of, and a history that left out the newest turn would leave it
// answering a question it cannot see.
func modelConversationTurns(turns []turn) []model.ConversationTurn {
	out := make([]model.ConversationTurn, 0, len(turns))
	for _, t := range turns {
		one := model.ConversationTurn{
			Role:     modelSpeakerRole(t.speaker),
			Content:  t.content,
			Sequence: t.sequence,
			At:       t.at,
			Partial:  t.partial,
		}
		if t.speaker != nil {
			one.Name = t.speaker.Name
		}
		out = append(out, one)
	}
	return out
}

// modelSpeakerRole says who said a turn, in the words the prompt uses. A turn whose
// document has no speaker is stated as the participant: the agent names
// itself on every turn it writes, so a turn with no name is not one of its.
func modelSpeakerRole(speaker *mnemonic.Speaker) model.SpeakerRole {
	if speaker != nil && speaker.Role == mnemonic.SpeakerAgent {
		return model.SpeakerAgent
	}
	return model.SpeakerUser
}

// modelMemoryRecords turns what a recall returned into the records put in an
// agent's prompt. Each provider writes them in the shape its model reads best,
// so this decides what is included and not how it is written.
//
// A record includes its ID only when the agent has a tool that takes one, so an
// ID in a prompt is always one the agent can use.
func modelMemoryRecords(records []mnemonic.Scored[mnemonic.Memory], withIdentity bool) []model.MemoryRecord {
	out := make([]model.MemoryRecord, 0, len(records))
	for _, record := range records {
		out = append(out, modelMemoryRecord(record.Record, withIdentity))
	}
	return out
}

// modelMemoryRecord is one record from a recall.
func modelMemoryRecord(m mnemonic.Memory, withIdentity bool) model.MemoryRecord {
	record := model.MemoryRecord{
		Kind:  modelMemoryKind(m.Ref.Type),
		Text:  m.Text,
		Topic: m.Topic,
		At:    m.At,
		From:  m.Period.Start,
		Until: m.Period.End,
	}
	if withIdentity {
		record.ID = recordIdentity(m.Ref)
	}
	if m.Speaker != nil {
		record.Speaker = m.Speaker.Name
	}
	return record
}

// renderToolReplyRecords writes records the way an agent's prompt writes them, with no
// element around them. A tool replies with this, because the reply is a record
// and not a section of a prompt.
func renderToolReplyRecords(records []mnemonic.Scored[mnemonic.Memory], withIdentity bool) string {
	var sb strings.Builder
	for _, record := range records {
		model.WriteMemoryXML(&sb, modelMemoryRecord(record.Record, withIdentity))
	}
	return sb.String()
}

// modelMemoryKind is what one record is, as an agent's prompt names it.
func modelMemoryKind(kind mnemonic.RecordType) model.MemoryKind {
	switch kind {
	case mnemonic.RecordObservation:
		return model.MemorySummary
	case mnemonic.RecordChunk:
		return model.MemoryQuote
	default:
		return model.MemoryFact
	}
}

// recordIdentity names one record of a memory store, for an agent to name back
// in a tool call. A mesh holds one store, so the kind and the number of the
// record name it on their own.
func recordIdentity(ref mnemonic.RecordRef) string {
	return fmt.Sprintf("%s-%d", ref.Type, ref.ID)
}

// parseRecordIdentity reads back what recordIdentity wrote.
func parseRecordIdentity(id string) (mnemonic.RecordRef, error) {
	kind, digits, ok := strings.Cut(id, "-")
	if !ok {
		return mnemonic.RecordRef{}, fmt.Errorf("memory: %q names no record", id)
	}
	switch mnemonic.RecordType(kind) {
	case mnemonic.RecordChunk, mnemonic.RecordFact, mnemonic.RecordObservation:
	default:
		return mnemonic.RecordRef{}, fmt.Errorf("memory: %q is not a kind of record", kind)
	}
	number, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return mnemonic.RecordRef{}, fmt.Errorf("memory: %q names no record: %w", id, err)
	}
	return mnemonic.RecordRef{Type: mnemonic.RecordType(kind), ID: number}, nil
}

// memoryOfFact returns one fact as a recall would, so that it is
// written the way every other fact is.
func memoryOfFact(fact mnemonic.Fact) mnemonic.Memory {
	return mnemonic.Memory{
		Ref:    mnemonic.RecordRef{Type: mnemonic.RecordFact, ID: int64(fact.ID)},
		Text:   fact.Text,
		At:     fact.ObservedAt,
		Period: fact.Period,
		Class:  fact.Class,
		Tags:   fact.Tags,
	}
}

// renderToolReplyChunks writes chunks the way an injection writes quotes, for a tool
// that replies with the quotes around a record.
func renderToolReplyChunks(chunks []mnemonic.Chunk, withIdentity bool) string {
	var sb strings.Builder
	for _, chunk := range chunks {
		model.WriteMemoryXML(&sb, modelMemoryRecord(mnemonic.Memory{
			Ref:      mnemonic.RecordRef{Type: mnemonic.RecordChunk, ID: int64(chunk.ID)},
			Text:     chunk.Text,
			At:       chunk.Time,
			Tags:     chunk.Tags,
			Speaker:  chunk.Speaker,
			Index:    chunk.Index,
			Sequence: chunk.Sequence,
			Document: chunk.Document,
		}, withIdentity))
	}
	return sb.String()
}
