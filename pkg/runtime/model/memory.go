package model

import (
	"strings"
	"time"
)

// A MemoryKind is what one recalled record is.
//
// The three differ in how far they are from what was said: a quote is the words
// themselves, a fact is one claim taken from them, and a summary is written over
// many facts. A model treats them differently, so each is named.
type MemoryKind string

const (
	// MemoryQuote is a passage of a conversation, as it was said.
	MemoryQuote MemoryKind = "quote"

	// MemoryFact is one claim, taken from a passage or written by an agent.
	MemoryFact MemoryKind = "fact"

	// MemorySummary is written over many facts and repeats no source wording.
	MemorySummary MemoryKind = "summary"
)

// A MemoryRecord is one record that a recall returned, with what is known about
// it. Every field but Kind and Text is optional, and an encoder omits the ones
// that are unset.
type MemoryRecord struct {
	Kind MemoryKind
	Text string

	// ID names this record, for an agent that can read further around it. Leave
	// it empty when the agent has no tool that takes an ID.
	ID string

	// Topic is what the record is about, if it was written with one.
	Topic string

	// Speaker is who said the words of a quote. Facts and summaries have none.
	Speaker string

	// At is when a quote was said. From and Until are the period a fact or
	// summary covers, and either end may be unset.
	At    time.Time
	From  time.Time
	Until time.Time
}

// NewMemoryPart returns the part that carries what a recall found into the
// prompt of an agent.
//
// It carries the records rather than rendered text, so each model can be given
// them in the shape it reads best. The part is put in the conversation, before
// the input it was recalled for, rather than in the system prompt: a record
// distilled from what someone said should not outrank the agent's own
// instructions in a later conversation.
//
// Description is a line the application writes saying what the records are and
// what to do with them. It may be empty.
func NewMemoryPart(description string, records []MemoryRecord) MessagePart {
	return memoryPart{description: description, records: records}
}

type memoryPart struct {
	description string
	records     []MemoryRecord
}

func (m memoryPart) EncodeMessagePart(encoder MessagePartEncoder) {
	encoder.EncodeMemoryPart(m.description, m.records)
}

// RenderMemoriesXML writes the records as a memories element, one element for
// each record inside it, with what is known about each written as attributes.
//
// Encoders call this when they have no better format for their model. Each
// encoder decides for itself, and one whose model prefers another form uses
// that.
func RenderMemoriesXML(description string, records []MemoryRecord) string {
	var sb strings.Builder
	sb.WriteString("<memories>\n")
	if description != "" {
		sb.WriteString(description)
		if !strings.HasSuffix(description, "\n") {
			sb.WriteString("\n")
		}
	}
	for _, record := range records {
		WriteMemoryXML(&sb, record)
	}
	sb.WriteString("</memories>\n")
	return sb.String()
}

// WriteMemoryXML writes one record as an element named for its kind, with what
// is known about it written as attributes and its text as the body.
//
// It is what [RenderMemoriesXML] writes each record with, and what an
// application writes a record with where it hands one back on its own, such as
// the answer to a tool that reads around a record the agent was given.
func WriteMemoryXML(sb *strings.Builder, record MemoryRecord) {
	element := string(record.Kind)
	if element == "" {
		element = string(MemoryFact)
	}
	sb.WriteString("<")
	sb.WriteString(element)
	writeMemoryAttribute(sb, "id", record.ID)
	writeMemoryAttribute(sb, "about", record.Topic)
	writeMemoryAttribute(sb, "said_by", record.Speaker)
	writeMemoryTime(sb, "on", record.At)
	writeMemoryTime(sb, "from", record.From)
	writeMemoryTime(sb, "until", record.Until)
	sb.WriteString(">\n")
	sb.WriteString(record.Text)
	if !strings.HasSuffix(record.Text, "\n") {
		sb.WriteString("\n")
	}
	sb.WriteString("</")
	sb.WriteString(element)
	sb.WriteString(">\n")
}

// writeMemoryAttribute writes one attribute, and nothing for a value that is
// empty. A value is written in quotes, with the quotes of its own escaped.
func writeMemoryAttribute(sb *strings.Builder, name, value string) {
	if value == "" {
		return
	}
	sb.WriteString(" ")
	sb.WriteString(name)
	sb.WriteString(`="`)
	sb.WriteString(strings.ReplaceAll(value, `"`, "&quot;"))
	sb.WriteString(`"`)
}

// writeMemoryTime writes one attribute holding a day, and nothing for a time
// that is not set.
func writeMemoryTime(sb *strings.Builder, name string, at time.Time) {
	if at.IsZero() {
		return
	}
	writeMemoryAttribute(sb, name, at.UTC().Format(time.DateOnly))
}
