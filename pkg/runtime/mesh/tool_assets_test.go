package mesh

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// assetConversation is a conversation that records the assets linked to it
// and holds none. Only the methods these tests reach are implemented.
type assetConversation struct {
	conversation.Conversation
	linked    []string
	resources int
}

func (c *assetConversation) LinkAsset(_ context.Context, id string) error {
	c.linked = append(c.linked, id)
	return nil
}

func (c *assetConversation) GetAsset(context.Context, string) (asset.Asset, error) {
	return nil, asset.ErrNotFound
}

func (c *assetConversation) AddResource(_ context.Context, d *resource.Descriptor) (*resource.Resource, error) {
	c.resources++
	return &resource.Resource{Handle: "r" + strconv.Itoa(c.resources), Descriptor: *d}, nil
}

// Every asset a tool's output holds is linked: one a resource is held in, the
// content of a resource from a server, and a reference among plain values,
// however deep.
func TestToolResponseLinksAssets(t *testing.T) {
	convo := &assetConversation{}
	_, err := toolResponseToValues(context.Background(), convo, &externaltool.CallResponse{Output: []any{
		&resource.Returned{
			Resource: resource.Descriptor{Source: resource.SourceAsset, URI: resource.AssetURI("image")},
			Content:  resource.AssetReference("image"),
		},
		&resource.Returned{
			Resource: resource.Descriptor{Source: resource.MCPSource("conn"), URI: "doc://1"},
			Content:  resource.AssetReference("embedded"),
		},
		resource.AssetReference("read"),
		serializable.NewMap(serializable.ObjectProperty{
			Key:   "parts",
			Value: serializable.NewList(resource.AssetReference("nested")),
		}),
		serializable.VString("text"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(convo.linked)
	linked := slices.Compact(convo.linked)
	if want := []string{"embedded", "image", "nested", "read"}; !slices.Equal(linked, want) {
		t.Errorf("linked = %v, want %v", linked, want)
	}
}

// An asset that was deleted is shown as no longer available, and reading the
// rest goes on.
func TestDeletedAssetIsShownAsUnavailable(t *testing.T) {
	assets, err := readReferencedAssets(context.Background(), &assetConversation{}, nil,
		[]serializable.Value{resource.AssetReference("gone")})
	if err != nil {
		t.Fatal(err)
	}
	content, ok := assets["gone"]
	if !ok || content.Text != unavailableContent || !resource.IsText(content.MimeType) {
		t.Errorf("content = %+v, want the unavailable note as text", content)
	}
}
