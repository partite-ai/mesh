package tagparser

type ContentChunk interface {
	isContentChunk()
}

type TagStart struct {
	Name  string
	Attrs map[string]string
	Raw   string
}

func (TagStart) isContentChunk() {}

type TextChunk string

func (TextChunk) isContentChunk() {}

type TagEnd struct {
	Name string
	Raw  string
}

func (TagEnd) isContentChunk() {}
