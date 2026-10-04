package runtime_test

import (
	"context"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// Resources get handles r1, r2, ... in the order they enter a conversation. A
// resource added again from the same source and URI keeps its first handle and
// description, and each conversation counts its own.
func TestConversationResources(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, txDB := setupStore(t)

	newConversation := func() *runtime.Conversation {
		conv, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
			return cs.NewConversation(ctx, "mesh-1", "v1")
		})
		if err != nil {
			t.Fatalf("new conversation: %v", err)
		}
		return conv
	}
	add := func(conv *runtime.Conversation, descriptor resource.Descriptor) *resource.Resource {
		t.Helper()
		added, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*resource.Resource, error) {
			return conv.AddResource(ctx, &descriptor)
		})
		if err != nil {
			t.Fatalf("add resource: %v", err)
		}
		return added
	}

	conv := newConversation()
	server := resource.MCPSource("conn")
	first := add(conv, resource.Descriptor{
		Source: server, URI: "doc://1", Name: "one", MimeType: "text/plain",
		Meta: serializable.NewMap(serializable.ObjectProperty{Key: "pages", Value: serializable.VInt(3)}),
	})
	second := add(conv, resource.Descriptor{Source: resource.SourceAsset, URI: resource.AssetURI("a"), MimeType: "image/png"})
	again := add(conv, resource.Descriptor{Source: server, URI: "doc://1", Name: "renamed", MimeType: "text/plain"})
	sameURIElsewhere := add(conv, resource.Descriptor{Source: resource.MCPSource("other"), URI: "doc://1"})

	if first.Handle != "r1" || second.Handle != "r2" || sameURIElsewhere.Handle != "r3" {
		t.Errorf("handles = %s, %s, %s; want r1, r2, r3", first.Handle, second.Handle, sameURIElsewhere.Handle)
	}
	if again.Handle != "r1" || again.Name != "one" {
		t.Errorf("added again = %s %q; want r1 as first added", again.Handle, again.Name)
	}

	resources, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) ([]*resource.Resource, error) {
		return conv.Resources(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resources) != 3 {
		t.Fatalf("resources = %d, want 3", len(resources))
	}
	for i, want := range []string{"r1", "r2", "r3"} {
		if resources[i].Handle != want {
			t.Errorf("resource %d is %s, want %s", i, resources[i].Handle, want)
		}
	}
	meta, err := serializable.AppendJSON(nil, resources[0].Meta)
	if err != nil {
		t.Fatal(err)
	}
	if string(meta) != `{"pages":3}` {
		t.Errorf("meta = %s", meta)
	}
	if !resources[0].FromServer() || resources[1].FromServer() {
		t.Error("sources were not kept")
	}

	other := newConversation()
	if got := add(other, resource.Descriptor{Source: server, URI: "doc://1"}); got.Handle != "r1" {
		t.Errorf("another conversation's first resource is %s, want r1", got.Handle)
	}
}
