package openai

import "strings"

// The Models API returns ids only. This table keeps the ids the Responses
// API can run and drops the specialised models. A fine-tuned model is kept or
// dropped as the model it was tuned from. A model the table misses is still
// reachable by typing its id into a profile.
var (
	chatPrefixes  = []string{"gpt-", "o1", "o3", "o4", "chatgpt-"}
	deniedMarkers = []string{
		"realtime", "audio", "transcribe", "tts", "image", "search",
		"moderation", "embedding", "instruct",
	}
	embeddingPrefix = "text-embedding-"
)

func isChatModel(id string) bool {
	id = baseModelID(id)
	allowed := false
	for _, p := range chatPrefixes {
		if strings.HasPrefix(id, p) {
			allowed = true
			break
		}
	}
	if !allowed {
		return false
	}
	for _, marker := range deniedMarkers {
		if strings.Contains(id, marker) {
			return false
		}
	}
	return true
}

func isEmbeddingModel(id string) bool {
	return strings.HasPrefix(id, embeddingPrefix)
}
