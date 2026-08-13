package grounding

import (
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type source struct {
	ref         serializable.VReference
	toolCallID  string
	data        []serializable.Value
	textChunkID string
	textContent string
}

type sourceExtractor struct {
	model.NullMessagePartEncoder
	err     error
	sources []*source
}

func (e *sourceExtractor) EncodeUserPromptPart(data serializable.Value) {
	data.Encode(e)
}

func (e *sourceExtractor) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	if isError {
		return
	}
	e.sources = append(e.sources, &source{
		toolCallID: callID,
		data:       output,
	})
	for _, v := range output {
		if v != nil {
			v.Encode(e)
		}
	}
}

func (e *sourceExtractor) Bool(v bool)     {}
func (e *sourceExtractor) Int(v int)       {}
func (e *sourceExtractor) Float(v float64) {}
func (e *sourceExtractor) String(v string) {}
func (e *sourceExtractor) Reference(v serializable.VReference) {
	e.sources = append(e.sources, &source{
		ref: v,
	})
}

func (e *sourceExtractor) List(v serializable.VList) {
	if e.err != nil {
		return
	}

	for _, item := range v.Items(&e.err) {
		if item != nil {
			item.Encode(e)
		}
	}
}

func (e *sourceExtractor) Map(v serializable.VMap) {
	if e.err != nil {
		return
	}

	chunkID, hasChunkID := v.Get("text_chunk_id")
	content, hasContent := v.Get("content")

	if hasChunkID && hasContent {
		_, chunkIDIsString := chunkID.(serializable.VString)
		_, contentIsString := content.(serializable.VString)
		if chunkIDIsString && contentIsString {
			e.sources = append(e.sources, &source{
				textChunkID: string(chunkID.(serializable.VString)),
				textContent: string(content.(serializable.VString)),
			})
		}
		return
	}

	for _, v := range v.Items() {
		if v != nil {
			v.Encode(e)
		}
	}
}
