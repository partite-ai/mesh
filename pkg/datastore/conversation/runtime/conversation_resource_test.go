package runtime_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func noSize() optional.Optional[int64] { return optional.Uninitialized[int64]() }

// Resources get handles r1, r2, ... in the order they enter a conversation. A
// link added again from the same connection and URI keeps its first handle
// and name. Any other kind gets a new handle each time, since its content may
// differ. Each conversation counts its own.
func TestConversationResources(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB, assets := setupStoreWithAssets(t)

	newConversation := func() *runtime.Conversation {
		conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
			return cs.NewConversation(ctx, "mesh-1", "v1")
		})
		if err != nil {
			t.Fatalf("new conversation: %v", err)
		}
		return conv
	}
	add := func(conv *runtime.Conversation, newResource func(ctx context.Context) resource.Resource) resource.Handle {
		t.Helper()
		added, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (resource.Handle, error) {
			return conv.AddResource(ctx, newResource(ctx))
		})
		if err != nil {
			t.Fatalf("add resource: %v", err)
		}
		return added
	}
	link := func(connectionID, name string) func(context.Context) resource.Resource {
		return func(context.Context) resource.Resource {
			return resource.NewLink(connectionID, "doc://1", name, "", "text/plain", noSize(), nil, false)
		}
	}
	embedded := func(ctx context.Context) resource.Resource {
		stored, err := assets.StoreAsset(ctx, &asset.AssetInfo{ContentType: "text/plain", Size: 2, Body: bytes.NewReader([]byte("hi"))})
		if err != nil {
			t.Fatal(err)
		}
		return resource.NewEmbedded(stored, "conn", "doc://1", "doc", nil, optional.Uninitialized[time.Time](), false)
	}

	conv := newConversation()
	first := add(conv, link("conn", "one"))
	again := add(conv, link("conn", "renamed"))
	elsewhere := add(conv, link("other", "one"))
	firstEmbedded := add(conv, embedded)
	secondEmbedded := add(conv, embedded)

	if name := again.Resource().Summary().Name; name != "one" {
		t.Errorf("added again, r1 is named %q, want its first name, one", name)
	}
	if first.ID() != "r1" || again.ID() != "r1" || elsewhere.ID() != "r2" || firstEmbedded.ID() != "r3" || secondEmbedded.ID() != "r4" {
		t.Errorf("handles = %s, %s, %s, %s, %s; want r1, r1, r2, r3, r4", first.ID(), again.ID(), elsewhere.ID(), firstEmbedded.ID(), secondEmbedded.ID())
	}

	handles, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) ([]resource.Handle, error) {
		return conv.Resources(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(handles) != 4 {
		t.Fatalf("resources = %d, want 4", len(handles))
	}
	if name := handles[0].Resource().Summary().Name; name != "one" {
		t.Errorf("r1 is named %q, want its first name, one", name)
	}

	other := newConversation()
	if got := add(other, link("conn", "one")); got.ID() != "r1" {
		t.Errorf("another conversation's first resource is %s, want r1", got.ID())
	}
}

// Each kind of resource is read back as the kind it was stored as, with what
// it was stored with, and opens to its content. A resource whose asset was
// deleted opens to ErrContentNotFound.
func TestConversationResourceKinds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB, assets := setupStoreWithAssets(t)
	modified := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	meta := serializable.NewMap(serializable.ObjectProperty{Key: "pages", Value: serializable.VInt(3)})

	handles, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) ([]resource.Handle, error) {
		conv, err := cs.NewConversation(ctx, "mesh-1", "v1")
		if err != nil {
			return nil, err
		}
		store := func(name, mediaType, data string) asset.Asset {
			stored, err := assets.StoreAsset(ctx, &asset.AssetInfo{Filename: name, ContentType: mediaType, Size: int64(len(data)), Body: bytes.NewReader([]byte(data))})
			if err != nil {
				t.Fatal(err)
			}
			return stored
		}
		deleted := store("", "image/png", "gone")
		for _, r := range []resource.Resource{
			resource.NewFile(store("q3.pdf", "application/pdf", "pdf")),
			resource.NewToolMedia(store("", "image/png", "png"), "conn", true),
			resource.NewEmbedded(store("", "text/x-rust", "fn main() {}"), "conn", "file:///main.rs", "main.rs", meta, optional.Of(modified), false),
			resource.NewLink("conn", "doc://1", "doc", "A document.", "text/plain", optional.Of[int64](42), meta, false),
			resource.NewReadResult(store("", "text/plain", "part"), "r4", time.Now(), optional.Of(10), optional.Of(4)),
			resource.NewToolMedia(deleted, "conn", false),
		} {
			if _, err := conv.AddResource(ctx, r); err != nil {
				return nil, err
			}
		}
		// The asset is released, and deleted as the retention worker would.
		if err := assets.DeleteAsset(ctx, deleted.ID()); err != nil {
			return nil, err
		}
		deletedID, err := common.ParseID[convdb.Asset](deleted.ID())
		if err != nil {
			return nil, err
		}
		if err := convdb.NewAssetQueries(txDB).DeleteUnlinkedAssets(ctx, []convdb.AssetID{deletedID}); err != nil {
			return nil, err
		}
		return conv.Resources(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}

	content := func(h resource.Handle) (string, error) {
		t.Helper()
		opener, ok := h.Resource().(resource.Opener)
		if !ok {
			t.Fatalf("%s does not open", h.ID())
		}
		return tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (string, error) {
			rc, err := opener.Open(ctx)
			if err != nil {
				return "", err
			}
			defer rc.Close()
			data, err := io.ReadAll(rc)
			return string(data), err
		})
	}

	file := handles[0].Resource().(*resource.File)
	if s := file.Summary(); s.Name != "q3.pdf" || s.MediaType != "application/pdf" {
		t.Errorf("file summary = %+v", s)
	}
	if got, err := content(handles[0]); err != nil || got != "pdf" {
		t.Errorf("file content = %q, %v", got, err)
	}

	media := handles[1].Resource().(*resource.ToolMedia)
	if !media.UserOnly() || media.ConnectionID() != "conn" {
		t.Errorf("tool media = user only %v, connection %q", media.UserOnly(), media.ConnectionID())
	}

	embedded := handles[2].Resource().(*resource.Embedded)
	if embedded.ServerReadRequest() != (resource.ServerReadRequest{ConnectionID: "conn", URI: "file:///main.rs"}) || embedded.URI() != "file:///main.rs" {
		t.Errorf("embedded = %+v", embedded.ServerReadRequest())
	}
	if s := embedded.Summary(); s.Name != "main.rs" || !s.AsOf.HasValue() || !s.AsOf.Value().Equal(modified) {
		t.Errorf("embedded summary = %+v", s)
	}
	if got, err := content(handles[2]); err != nil || got != "fn main() {}" {
		t.Errorf("embedded content = %q, %v", got, err)
	}

	link := handles[3].Resource().(*resource.Link)
	if s := link.Summary(); s.Name != "doc" || s.Description != "A document." || s.Size.Value() != 42 {
		t.Errorf("link summary = %+v", s)
	}
	encoded, err := serializable.AppendRawJSON(nil, link.Meta())
	if err != nil || string(encoded) != `{"pages":3}` {
		t.Errorf("link meta = %s, %v", encoded, err)
	}

	read := handles[4].Resource().(*resource.ReadResult)
	if s := read.Summary(); s.Of != "r4" || s.Offset.Value() != 10 || s.Limit.Value() != 4 || !s.ShowInFull {
		t.Errorf("read result summary = %+v", s)
	}
	if got, err := content(handles[4]); err != nil || got != "part" {
		t.Errorf("read result content = %q, %v", got, err)
	}

	if _, err := content(handles[5]); !errors.Is(err, resource.ErrContentNotFound) {
		t.Errorf("deleted content: err = %v, want ErrContentNotFound", err)
	}
	if s := handles[5].Resource().Summary(); s.MediaType != "image/png" {
		t.Errorf("deleted content summary = %+v, want the media type it was stored with", s)
	}
}

// A conversation's resources can be read by handle, a handle no resource has
// is left out, and a resource whose asset was deleted is read with content
// that is no longer found. The conversation says whether it holds resources,
// and the media types of those a tool can be handed: ones with a URI, not
// only for the user.
func TestConversationResourcesByHandle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB, assets := setupStoreWithAssets(t)
	inTx := func(fn func(ctx context.Context) error) {
		t.Helper()
		if _, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (struct{}, error) { return struct{}{}, fn(ctx) }); err != nil {
			t.Fatal(err)
		}
	}

	var conv *runtime.Conversation
	var deleted asset.Asset
	inTx(func(ctx context.Context) error {
		var err error
		if conv, err = cs.NewConversation(ctx, "mesh-1", "v1"); err != nil {
			return err
		}
		if held, err := conv.HasResources(ctx); err != nil || held {
			t.Errorf("a new conversation holds resources: %v, %v", held, err)
		}
		store := func(mediaType, data string) asset.Asset {
			stored, err := assets.StoreAsset(ctx, &asset.AssetInfo{ContentType: mediaType, Size: int64(len(data)), Body: bytes.NewReader([]byte(data))})
			if err != nil {
				t.Fatal(err)
			}
			return stored
		}
		deleted = store("image/png", "png")
		for _, r := range []resource.Resource{
			resource.NewFile(store("text/plain", "a note")),
			resource.NewToolMedia(deleted, "conn", false),
			resource.NewEmbedded(store("text/markdown", "# Doc"), "conn", "doc://1", "doc", nil, optional.Uninitialized[time.Time](), false),
			resource.NewLink("conn", "doc://2", "linked", "", "application/pdf", noSize(), nil, false),
			resource.NewLink("conn", "doc://3", "secret", "", "text/csv", noSize(), nil, true),
		} {
			if _, err := conv.AddResource(ctx, r); err != nil {
				return err
			}
		}
		// The asset is released, and deleted as the retention worker would.
		if err := assets.DeleteAsset(ctx, deleted.ID()); err != nil {
			return err
		}
		deletedID, err := common.ParseID[convdb.Asset](deleted.ID())
		if err != nil {
			return err
		}
		return convdb.NewAssetQueries(txDB).DeleteUnlinkedAssets(ctx, []convdb.AssetID{deletedID})
	})

	inTx(func(ctx context.Context) error {
		found, err := conv.ResourcesByHandle(ctx, "r3", "r1", "r9", "r2")
		if err != nil {
			return err
		}
		var ids []string
		for _, h := range found {
			ids = append(ids, h.ID())
		}
		if len(ids) != 3 || ids[0] != "r1" || ids[1] != "r2" || ids[2] != "r3" {
			t.Fatalf("found %v, want r1, r2 and r3 in order", ids)
		}
		note, err := asset.ReadAll(ctx, found[0].Resource().(*resource.File).Asset())
		if err != nil || string(note) != "a note" {
			t.Errorf("r1 content = %q, %v", note, err)
		}
		if _, err := found[1].Resource().(resource.Opener).Open(ctx); !errors.Is(err, resource.ErrContentNotFound) {
			t.Errorf("r2, whose asset was deleted, opens to %v, want content not found", err)
		}
		if none, err := conv.ResourcesByHandle(ctx); err != nil || len(none) != 0 {
			t.Errorf("no handles found %v, %v, want none", none, err)
		}

		if held, err := conv.HasResources(ctx); err != nil || !held {
			t.Errorf("holds resources = %v, %v, want true", held, err)
		}
		mediaTypes, err := conv.ResourceArgumentMediaTypes(ctx)
		if err != nil {
			return err
		}
		if len(mediaTypes) != 2 || !slices.Contains(mediaTypes, "text/markdown") || !slices.Contains(mediaTypes, "application/pdf") {
			t.Errorf("argument media types = %v, want the embedded document's and the link's", mediaTypes)
		}
		return nil
	})
}
