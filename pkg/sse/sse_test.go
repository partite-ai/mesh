package sse

import (
	"io"
	"iter"
	"strings"
	"testing"
)

func collectEvents(seq iter.Seq2[*Event, error]) ([]*Event, error) {
	var events []*Event
	for event, err := range seq {
		if err != nil {
			return events, err
		}
		events = append(events, event)
	}
	return events, nil
}

func TestReadSSEStream_SingleEvent(t *testing.T) {
	input := "id: 1\nevent: test\ndata: hello\n\n"
	seq := ReadEventStream(strings.NewReader(input))
	events, err := collectEvents(seq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	e := events[0]
	if e.ID != "1" || e.Type != "test" || e.Data != "hello" {
		t.Errorf("unexpected event: %+v", e)
	}
}

func TestReadSSEStream_MultipleEvents(t *testing.T) {
	input := "id: 1\ndata: foo\n\nid: 2\nevent: bar\ndata: baz\n\n"
	seq := ReadEventStream(strings.NewReader(input))
	events, err := collectEvents(seq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].ID != "1" || events[0].Type != "message" || events[0].Data != "foo" {
		t.Errorf("unexpected first event: %+v", events[0])
	}
	if events[1].ID != "2" || events[1].Type != "bar" || events[1].Data != "baz" {
		t.Errorf("unexpected second event: %+v", events[1])
	}
}

func TestReadSSEStream_DataMultiline(t *testing.T) {
	input := "data: line1\ndata: line2\n\n"
	seq := ReadEventStream(strings.NewReader(input))
	events, err := collectEvents(seq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	exp := "line1\nline2"
	if events[0].Data != exp {
		t.Errorf("expected data %q, got %q", exp, events[0].Data)
	}
}

func TestReadSSEStream_ColonComment(t *testing.T) {
	input := ": this is a comment\ndata: foo\n\n"
	seq := ReadEventStream(strings.NewReader(input))
	events, err := collectEvents(seq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Data != "foo" {
		t.Errorf("unexpected data: %q", events[0].Data)
	}
}

func TestReadSSEStream_EmptyDataField(t *testing.T) {
	input := "data\n\n"
	seq := ReadEventStream(strings.NewReader(input))
	events, err := collectEvents(seq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Data != "" {
		t.Errorf("expected data to empty, got %q", events[0].Data)
	}
}

func TestReadSSEStream_ConcurrentUse(t *testing.T) {
	input := "data: foo\n\n"
	seq := ReadEventStream(strings.NewReader(input))
	// First use
	events, err := collectEvents(seq)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	newEvents, newErr := collectEvents(seq)
	if newErr != io.EOF {
		t.Errorf("expected io.EOF on second use, got %v", newErr)
	}
	if len(newEvents) != 0 {
		t.Errorf("expected no events on second use, got %d", len(newEvents))
	}
}
