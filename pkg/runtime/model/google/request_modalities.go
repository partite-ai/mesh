package google

import (
	"google.golang.org/genai"
	"slices"
	"strings"
)

// requestModalities records only the media families sent to Gemini, not MIME
// subtypes, file locations, content bytes, tool data, or provider credentials.
func requestModalities(contents []*genai.Content, system *genai.Content) []string {
	var result []string
	add := func(modality string) {
		if !slices.Contains(result, modality) {
			result = append(result, modality)
		}
	}
	mime := func(value string) {
		family, _, _ := strings.Cut(strings.ToLower(value), "/")
		switch family {
		case "audio":
			add("AUDIO")
		case "video":
			add("VIDEO")
		case "image":
			add("IMAGE")
		case "text":
			add("TEXT")
		default:
			add("DOCUMENT")
		}
	}
	visit := func(content *genai.Content) {
		if content == nil {
			return
		}
		for _, part := range content.Parts {
			if part == nil {
				continue
			}
			if part.Text != "" {
				add("TEXT")
			}
			if part.InlineData != nil {
				mime(part.InlineData.MIMEType)
			}
			if part.FileData != nil {
				mime(part.FileData.MIMEType)
			}
			if part.FunctionResponse != nil {
				for _, media := range part.FunctionResponse.Parts {
					if media == nil {
						continue
					}
					if media.InlineData != nil {
						mime(media.InlineData.MIMEType)
					}
					if media.FileData != nil {
						mime(media.FileData.MIMEType)
					}
				}
			}
		}
	}
	visit(system)
	for _, content := range contents {
		visit(content)
	}
	if len(result) == 0 {
		return []string{"TEXT"}
	}
	return result
}
