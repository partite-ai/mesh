package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

const (
	titanID    = "amazon.titan-embed-text-v2:0"
	cohereV3ID = "cohere.embed-english-v3"
	cohereV4ID = "us.cohere.embed-v4:0"
)

// embedServer serves InvokeModel and returns the request bodies.
func embedServer(t *testing.T, answer func(path string, body map[string]any) any) (bedrockProvider, func() []map[string]any) {
	t.Helper()
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("bad request body %s", raw)
		}
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if !strings.HasPrefix(r.URL.Path, "/model/") || !strings.HasSuffix(r.URL.Path, "/invoke") {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(answer(r.URL.Path, body))
	}))
	t.Cleanup(srv.Close)
	return bedrockProvider{endpoint: srv.URL, httpClient: srv.Client()}, func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), bodies...)
	}
}

func vector(size int, first float64) []float64 {
	v := make([]float64, size)
	v[0] = first
	return v
}

// The vector of an answer holds the number in its text.
func titanAnswer(size int) func(string, map[string]any) any {
	return func(_ string, body map[string]any) any {
		n, _ := strconv.Atoi(body["inputText"].(string))
		return map[string]any{"embedding": vector(size, float64(n)), "inputTextTokenCount": 1}
	}
}

func cohereAnswer(size int) func(string, map[string]any) any {
	return func(_ string, body map[string]any) any {
		var out [][]float64
		for _, text := range body["texts"].([]any) {
			n, _ := strconv.Atoi(text.(string))
			out = append(out, vector(size, float64(n)))
		}
		return map[string]any{"id": "x", "embeddings": map[string]any{"float": out}}
	}
}

func numberedTexts(n int) []string {
	texts := make([]string, n)
	for i := range texts {
		texts[i] = strconv.Itoa(i)
	}
	return texts
}

func newTestEmbedder(t *testing.T, p bedrockProvider, profile *model.EmbeddingProfileConfig) model.Embedder {
	t.Helper()
	e, err := p.NewEmbedder(context.Background(), apiKeyConfig(), apiKeySecrets, profile)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestTitanEmbedsEachTextInOrder(t *testing.T) {
	p, bodies := embedServer(t, titanAnswer(1024))
	e := newTestEmbedder(t, p, &model.EmbeddingProfileConfig{Model: titanID, Dimensions: 1024})
	got, err := e.Embed(context.Background(), numberedTexts(20))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 20 || len(bodies()) != 20 {
		t.Fatalf("got %d vectors from %d calls, want 20 and 20", len(got), len(bodies()))
	}
	for i, v := range got {
		if v[0] != float32(i) {
			t.Errorf("vector %d holds %v", i, v[0])
		}
	}
}

func TestCohereBatchesTextsInOrder(t *testing.T) {
	p, bodies := embedServer(t, cohereAnswer(1024))
	e := newTestEmbedder(t, p, &model.EmbeddingProfileConfig{Model: cohereV3ID, Dimensions: 1024})
	got, err := e.Embed(context.Background(), numberedTexts(200))
	if err != nil {
		t.Fatal(err)
	}
	var sizes []int
	for _, b := range bodies() {
		sizes = append(sizes, len(b["texts"].([]any)))
	}
	if fmt.Sprint(sizes) != "[96 96 8]" {
		t.Errorf("batch sizes = %v", sizes)
	}
	for i, v := range got {
		if v[0] != float32(i) {
			t.Fatalf("vector %d holds %v", i, v[0])
		}
	}
}

// Cohere fails the whole batch if one text is too long, unless the request
// asks it to cut long texts. Embed v3 names the end END, and Embed v4 names it
// RIGHT.
func TestTheEmbedRequestBody(t *testing.T) {
	cases := []struct {
		name    string
		profile model.EmbeddingProfileConfig
		answer  func(string, map[string]any) any
		key     string
		want    any
	}{
		{"Titan normalizes", model.EmbeddingProfileConfig{Model: titanID, Dimensions: 1024}, titanAnswer(1024), "normalize", true},
		{"Titan sends no dimensions by default", model.EmbeddingProfileConfig{Model: titanID, Dimensions: 512}, titanAnswer(512), "dimensions", nil},
		{"Titan sends dimensions when asked", model.EmbeddingProfileConfig{Model: titanID, Dimensions: 512, SendDimensions: true}, titanAnswer(512), "dimensions", float64(512)},
		{"Cohere asks for float vectors", model.EmbeddingProfileConfig{Model: cohereV3ID, Dimensions: 1024}, cohereAnswer(1024), "embedding_types", []any{"float"}},
		{"Cohere sends search_document by default", model.EmbeddingProfileConfig{Model: cohereV3ID, Dimensions: 1024}, cohereAnswer(1024), "input_type", "search_document"},
		{"Cohere sends the task type as the input type", model.EmbeddingProfileConfig{Model: cohereV3ID, Dimensions: 1024, TaskType: "clustering"}, cohereAnswer(1024), "input_type", "clustering"},
		{"Cohere v3 cuts the end", model.EmbeddingProfileConfig{Model: cohereV3ID, Dimensions: 1024}, cohereAnswer(1024), "truncate", "END"},
		{"Cohere v4 cuts the right", model.EmbeddingProfileConfig{Model: cohereV4ID, Dimensions: 1024}, cohereAnswer(1024), "truncate", "RIGHT"},
		{"Cohere v4 sends the output dimension", model.EmbeddingProfileConfig{Model: cohereV4ID, Dimensions: 256, SendDimensions: true}, cohereAnswer(256), "output_dimension", float64(256)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, bodies := embedServer(t, tc.answer)
			e := newTestEmbedder(t, p, &tc.profile)
			if _, err := e.Embed(context.Background(), []string{"1"}); err != nil {
				t.Fatal(err)
			}
			got, has := bodies()[0][tc.key]
			if tc.want == nil && has {
				t.Errorf("%s = %v, want it absent", tc.key, got)
			} else if tc.want != nil && !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s = %v, want %v", tc.key, got, tc.want)
			}
		})
	}
}

func TestNewEmbedderRejectsABadProfile(t *testing.T) {
	cases := []struct {
		name    string
		profile model.EmbeddingProfileConfig
		wantErr string
	}{
		{"Titan with a task type", model.EmbeddingProfileConfig{Model: titanID, Dimensions: 1024, TaskType: "search_query"}, "Amazon Titan embeddings do not accept taskType"},
		{"Titan with a dimension outside the set", model.EmbeddingProfileConfig{Model: titanID, Dimensions: 300, SendDimensions: true}, "Amazon Titan embeddings accept dimensions 256, 512, or 1024"},
		{"Cohere with an unknown task type", model.EmbeddingProfileConfig{Model: cohereV3ID, Dimensions: 1024, TaskType: "RETRIEVAL_QUERY"}, "Cohere embeddings accept taskType search_document, search_query, classification, or clustering"},
		{"Cohere v3 with sendDimensions", model.EmbeddingProfileConfig{Model: cohereV3ID, Dimensions: 1024, SendDimensions: true}, "Cohere Embed v3 has a fixed size of 1024 dimensions"},
		{"Cohere v4 with a dimension outside the set", model.EmbeddingProfileConfig{Model: cohereV4ID, Dimensions: 300, SendDimensions: true}, "Cohere Embed v4 accepts dimensions 256, 512, 1024, or 1536"},
		{"chat model", model.EmbeddingProfileConfig{Model: novaID, Dimensions: 1024}, novaID + " is not an embedding model"},
		{"no dimensions", model.EmbeddingProfileConfig{Model: titanID}, "embedding profile has 0 dimensions, want a positive number"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := bedrockProvider{}.NewEmbedder(context.Background(), apiKeyConfig(), apiKeySecrets, &tc.profile)
			if err == nil || err.Error() != tc.wantErr {
				t.Errorf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestAVectorOfTheWrongSizeIsADimensionMismatch(t *testing.T) {
	for _, id := range []string{titanID, cohereV4ID} {
		answer := titanAnswer(10)
		if id == cohereV4ID {
			answer = cohereAnswer(10)
		}
		p, _ := embedServer(t, answer)
		e := newTestEmbedder(t, p, &model.EmbeddingProfileConfig{Model: id, Dimensions: 1024})
		_, err := e.Embed(context.Background(), []string{"1"})
		if !errors.Is(err, model.ErrDimensionMismatch) {
			t.Errorf("%s: err = %v", id, err)
		}
	}
}

func TestNoTextsMakeNoCall(t *testing.T) {
	p, bodies := embedServer(t, titanAnswer(1024))
	e := newTestEmbedder(t, p, &model.EmbeddingProfileConfig{Model: titanID, Dimensions: 1024})
	got, err := e.Embed(context.Background(), nil)
	if err != nil || len(got) != 0 || len(bodies()) != 0 {
		t.Errorf("got %v, %v, %d calls", got, err, len(bodies()))
	}
}
