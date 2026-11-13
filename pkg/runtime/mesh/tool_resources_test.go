package mesh

import (
	"context"
	"strconv"
	"testing"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// resourceConversation is a conversation that records the resources added to
// it. Only the methods these tests reach are implemented.
type resourceConversation struct {
	conversation.Conversation
	added []resource.Resource
}

func (c *resourceConversation) AddResource(_ context.Context, r resource.Resource) (resource.Handle, error) {
	c.added = append(c.added, r)
	return resource.NewHandle("r"+strconv.Itoa(len(c.added)), r), nil
}

// Each resource a tool returned enters the conversation and appears in the
// result by its handle, where it was. One only for the user enters the
// conversation and does not appear. Other values are kept as they are.
func TestToolResponseAddsResources(t *testing.T) {
	convo := &resourceConversation{}
	image := resource.NewToolMedia(assettest.New("a1", "image/png", []byte("png")), "conn", false)
	forUser := resource.NewToolMedia(assettest.New("a2", "image/png", []byte("png")), "conn", true)
	values, err := toolResponseToValues(context.Background(), convo, &externaltool.CallResponse{Output: []any{
		serializable.VString("before"),
		image,
		forUser,
		serializable.VString("after"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(convo.added) != 2 || convo.added[0] != image || convo.added[1] != forUser {
		t.Errorf("added = %v, want both resources", convo.added)
	}
	encoded, err := serializable.AppendRawJSON(nil, serializable.NewList(values...))
	if err != nil {
		t.Fatal(err)
	}
	if want := `["before",{"$ref":"resource://r1"},"after"]`; string(encoded) != want {
		t.Errorf("values = %s, want %s", encoded, want)
	}
}
