package tagparser

import (
	"fmt"
	"io"
)

type TagWriter struct {
	w io.Writer
}

func NewTagWriter(w io.Writer) *TagWriter {
	return &TagWriter{w: w}
}

func (tw *TagWriter) WriteContent(event ContentChunk) (int, error) {
	switch event := event.(type) {
	case TextChunk:
		return tw.w.Write([]byte(event))
	case TagStart:
		return tw.w.Write([]byte(event.Raw))
	case TagEnd:
		return tw.w.Write([]byte(event.Raw))
	default:
		return 0, fmt.Errorf("unknown event type: %T", event)
	}
}
