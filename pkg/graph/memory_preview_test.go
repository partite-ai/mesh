package graph

import (
	"strings"
	"testing"

	"github.com/partite-ai/mnemonic"
	mnemonicsqlite "github.com/partite-ai/mnemonic/store/sqlite"
)

// engineWithDocument opens a memory engine over a file of its own and ingests
// one document, and returns the engine and the document.
func engineWithDocument(t *testing.T, text string, opts ...mnemonic.Option) (*mnemonic.Engine, mnemonic.DocumentID) {
	t.Helper()
	store, err := mnemonicsqlite.Open(t.Context(), "file:"+t.TempDir()+"/memory.db")
	if err != nil {
		t.Fatalf("open the memory store: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	engine, err := mnemonic.New(store, opts...)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	t.Cleanup(func() { engine.Close(false) })

	id, err := engine.Ingest(t.Context(), "tenant", mnemonic.DocumentInput{}, strings.NewReader(text))
	if err != nil {
		t.Fatalf("Ingest() = %v", err)
	}
	return engine, id
}

// A document reached by following a record to its source has no preview of its
// own, so the resolver reads one. It answers what a list of documents answers.
func TestThePreviewOfOneDocumentMatchesWhatAListReads(t *testing.T) {
	const long = "héllo, the elephant sat down on the small blue chair. "
	for _, tc := range []struct {
		name string
		text string
		opts []mnemonic.Option
	}{
		{name: "a document shorter than the preview", text: "the elephant sat down"},
		{name: "a document longer than the preview", text: strings.Repeat(long, 20)},
		{
			name: "a document of several chunks",
			text: strings.Repeat(long, 8),
			opts: []mnemonic.Option{mnemonic.WithChunkBudget(30)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine, id := engineWithDocument(t, tc.text, tc.opts...)

			listed, err := engine.Documents(t.Context(), "tenant",
				mnemonic.DocumentSearch{Preview: documentPreviewChars})
			if err != nil {
				t.Fatalf("Documents() = %v", err)
			}
			if len(listed.Records) != 1 {
				t.Fatalf("Documents() returned %d, want the one that was ingested", len(listed.Records))
			}
			want := listed.Records[0]

			text, truncated, err := documentPreview(t.Context(), engine, "tenant", id)
			if err != nil {
				t.Fatalf("documentPreview() = %v", err)
			}
			if text != want.Preview {
				t.Errorf("the preview reads %q, want the %q a list reads", text, want.Preview)
			}
			if truncated != want.PreviewTruncated {
				t.Errorf("truncated = %v, want the %v a list reads", truncated, want.PreviewTruncated)
			}
		})
	}
}
