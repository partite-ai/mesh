package google

import (
	"google.golang.org/genai"
	"slices"
	"testing"
)

func TestGoogleRequestModalities(t *testing.T) {
	for _, tc := range []struct {
		name     string
		contents []*genai.Content
		system   *genai.Content
		want     []string
	}{
		{name: "empty_text", want: []string{"TEXT"}},
		{name: "audio", contents: []*genai.Content{{Parts: []*genai.Part{{Text: "listen"}, {InlineData: &genai.Blob{MIMEType: "audio/mpeg"}}}}}, want: []string{"TEXT", "AUDIO"}},
		{name: "file_audio", contents: []*genai.Content{{Parts: []*genai.Part{{FileData: &genai.FileData{MIMEType: "audio/wav", FileURI: "secret-uri"}}}}}, want: []string{"AUDIO"}},
		{name: "tool_audio", contents: []*genai.Content{{Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{Parts: []*genai.FunctionResponsePart{genai.NewFunctionResponsePartFromBytes([]byte("secret-content"), "audio/mpeg")}}}}}}, want: []string{"AUDIO"}},
		{name: "system", system: &genai.Content{Parts: []*genai.Part{{Text: "instructions"}}}, contents: []*genai.Content{{Parts: []*genai.Part{{InlineData: &genai.Blob{MIMEType: "image/png"}}, {InlineData: &genai.Blob{MIMEType: "image/jpeg"}}}}}, want: []string{"TEXT", "IMAGE"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := requestModalities(tc.contents, tc.system); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
