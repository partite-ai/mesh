package tagparser

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

const eof = rune(-1)

type captureReader struct {
	reader      *bufio.Reader
	buf         bytes.Buffer
	lastCapSize int
}

func newCaptureReader(reader *bufio.Reader) *captureReader {
	return &captureReader{
		reader: reader,
	}
}

func (r *captureReader) readRune() (rune, error) {
	rn, s, err := r.reader.ReadRune()
	// A read that captured nothing, such as one at the end, leaves nothing
	// for unreadRune to take back.
	r.lastCapSize = s
	if s > 0 {
		r.buf.WriteRune(rn)
	} else if errors.Is(err, io.EOF) {
		return eof, nil
	}
	return rn, err
}

func (r *captureReader) unreadRune() {
	_ = r.reader.UnreadRune()
	r.buf.Truncate(r.buf.Len() - r.lastCapSize)
}

func (r *captureReader) capture() TextChunk {
	return TextChunk(r.buf.String())
}

func (r *captureReader) resetCapture() {
	r.buf.Reset()
}

func (r *captureReader) captureLen() int {
	return r.buf.Len()
}
