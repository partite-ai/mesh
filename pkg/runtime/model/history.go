package model

import (
	"strconv"
	"strings"
	"time"
)

// A SpeakerRole is who said one turn of a conversation.
type SpeakerRole string

const (
	// SpeakerUser is anyone but the agent.
	SpeakerUser SpeakerRole = "user"

	// SpeakerAgent is the agent itself.
	SpeakerAgent SpeakerRole = "agent"
)

// A ConversationTurn is one turn of a conversation that an agent is given to
// read. Every field but Role and Content is optional, and an encoder leaves out
// what a turn does not hold.
type ConversationTurn struct {
	Role    SpeakerRole
	Content string

	// Sequence is where this turn sits in the conversation, counted from one.
	Sequence int64

	// Name is who said it, where the turn was recorded with a name.
	Name string

	// At is when it was said.
	At time.Time

	// Partial means the budget covered only part of this turn,
	// so the agent reads it knowing that words are missing.
	Partial bool
}

// NewConversationHistoryPart returns the part that carries what was said in a
// conversation into an agent's prompt.
//
// It holds the turns rather than the text of them, so each model is given them
// in the shape it reads best. The part is put in the conversation, before the
// input it is background for, and not in the system prompt: a turn is what was
// said to the agent, and giving it the standing of an instruction would let a
// turn that reads as one outrank the task instructions of the agent.
//
// The turns are given oldest first. What the budget left out is read from the
// sequence of each turn rather than counted: the turns of a conversation are
// numbered from one with no gap between them, so a jump in the sequence is a
// stretch that is not here.
func NewConversationHistoryPart(turns []ConversationTurn) MessagePart {
	return conversationHistoryPart{turns: turns}
}

type conversationHistoryPart struct {
	turns []ConversationTurn
}

func (h conversationHistoryPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeConversationHistoryPart(h.turns)
}

// RenderConversationHistoryXML writes the turns as a conversation_history
// element, one turn element inside it for each turn, with what is known about
// each written as attributes.
//
// A stretch that is not here is written where it falls, as a turns_omitted
// element holding how many turns it covers. What the budget kept is not always
// the end of the conversation: a history selected by what it says holds the
// turns that answer the question, wherever in the conversation they were said,
// so the gaps between them are as much a part of what the agent reads as the
// turns are.
//
// The content of a turn is written on lines of its own, so that nothing in it can be
// read as the end of that turn. It is what an encoder calls that has no better
// shape for a model to read.
func RenderConversationHistoryXML(turns []ConversationTurn) string {
	var sb strings.Builder
	sb.WriteString("<conversation_history>\n")
	sb.WriteString("What was said in this conversation, oldest first.\n")
	// The turn before the first one is the start of the conversation, so a
	// first turn numbered above one shows the stretch before it.
	var last int64
	for _, turn := range turns {
		writeOmittedXML(&sb, last, turn.Sequence)
		writeTurnXML(&sb, turn)
		if turn.Sequence > 0 {
			last = turn.Sequence
		} else {
			// Nothing can be said about what lies between a turn with
			// no sequence and the turn after it.
			last = -1
		}
	}
	sb.WriteString("</conversation_history>\n")
	return sb.String()
}

// writeOmittedXML writes the stretch between two turns that is not here, and
// nothing where the two follow each other.
//
// A turn with no sequence ends the counting: nothing can be said about
// what is between it and the turn before it.
func writeOmittedXML(sb *strings.Builder, last, next int64) {
	if next <= 0 || last < 0 {
		return
	}
	held := next - last - 1
	if held <= 0 {
		return
	}
	sb.WriteString("<turns_omitted count=")
	sb.WriteString(strconv.Quote(strconv.FormatInt(held, 10)))
	sb.WriteString("/>\n")
}

// writeTurnXML writes one turn and what is known about it.
func writeTurnXML(sb *strings.Builder, turn ConversationTurn) {
	role := turn.Role
	if role == "" {
		role = SpeakerUser
	}
	sb.WriteString("<turn")
	writeTurnAttribute(sb, "seq", strconv.FormatInt(turn.Sequence, 10))
	writeTurnAttribute(sb, "from", string(role))
	if turn.Name != "" {
		writeTurnAttribute(sb, "name", turn.Name)
	}
	if !turn.At.IsZero() {
		writeTurnAttribute(sb, "at", turn.At.UTC().Format(time.RFC3339))
	}
	if turn.Partial {
		writeTurnAttribute(sb, "partial", "true")
	}
	sb.WriteString(">\n")
	sb.WriteString(turn.Content)
	if !strings.HasSuffix(turn.Content, "\n") {
		sb.WriteString("\n")
	}
	sb.WriteString("</turn>\n")
}

// writeTurnAttribute writes one attribute, with the quotes of its value escaped
// so that a name holding one cannot end the attribute.
func writeTurnAttribute(sb *strings.Builder, name, value string) {
	sb.WriteString(" ")
	sb.WriteString(name)
	sb.WriteString("=")
	sb.WriteString(strconv.Quote(value))
}
