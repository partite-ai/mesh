package mcp

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/asset/memstore"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// Reading a resource whose content mesh has adds a read result, stored as an
// asset of its own, since an asset belongs to one resource: a read of all of
// it holds all of the content, and a read of a part of its text holds that
// part.
func TestReadOfContentMeshHas(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	gateway := &Gateway{assetStore: store}
	note := assettest.New("note", "text/plain", []byte("hello world"))
	file := resource.NewFile(note)

	read := func(offset, limit int) *resource.ReadResult {
		t.Helper()
		request := &openedReadRequest{gateway: gateway, opener: file, read: &queuedRead{Handle: "r1", Offset: offset, Limit: limit}}
		result, err := request.Commit(ctx, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		reply, ok := result.Reply()
		if !ok || len(reply.Output) != 1 {
			t.Fatalf("reply = %+v", reply)
		}
		readResult, ok := reply.Output[0].(*resource.ReadResult)
		if !ok {
			t.Fatalf("output = %T, want a read result", reply.Output[0])
		}
		return readResult
	}

	whole := read(0, 0)
	if data, err := asset.ReadAll(ctx, whole.Asset()); whole.Asset() == note || err != nil || string(data) != "hello world" {
		t.Errorf("a whole read is held in %v with %q, %v; want an asset of its own with all of the content", whole.Asset(), data, err)
	}
	part := read(6, 5)
	if data, err := asset.ReadAll(ctx, part.Asset()); err != nil || string(data) != "world" {
		t.Errorf("part = %q, %v, want world", data, err)
	}
	if s := part.Summary(); s.Of != "r1" || s.Offset.Value() != 6 || s.Limit.Value() != 5 {
		t.Errorf("part summary = %+v", s)
	}

	note.Deleted = true
	request := &openedReadRequest{gateway: gateway, opener: file, read: &queuedRead{Handle: "r1"}}
	result, err := request.Commit(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if reply, _ := result.Reply(); !reply.IsError {
		t.Errorf("reading deleted content = %+v, want an error the agent sees", reply)
	}
}

func TestTextPart(t *testing.T) {
	tests := []struct {
		offset, limit int
		want          string
	}{
		{0, 0, "héllo wörld"},
		{6, 0, "wörld"},
		{1, 4, "éllo"},
		{6, 100, "wörld"},
		{100, 5, ""},
		{-3, 2, "hé"},
		{1, math.MaxInt, "éllo wörld"},
		{1024, math.MaxInt - 1000, ""},
	}
	for _, test := range tests {
		if got := textPart("héllo wörld", test.offset, test.limit); got != test.want {
			t.Errorf("textPart(offset %d, limit %d) = %q, want %q", test.offset, test.limit, got, test.want)
		}
	}
}

// resourcesConversation is a conversation that has resources and nothing else.
type resourcesConversation struct {
	conversation.Conversation
	handles []resource.Handle
}

func (c resourcesConversation) Resources(context.Context) ([]resource.Handle, error) {
	return c.handles, nil
}

func (c resourcesConversation) ResourcesByHandle(_ context.Context, handles ...string) ([]resource.Handle, error) {
	return resource.FindAll(c.handles, handles...), nil
}

func (c resourcesConversation) HasResources(context.Context) (bool, error) {
	return len(c.handles) > 0, nil
}

// A read result can't be read: the model is never shown its handle.
func TestAReadResultCannotBeRead(t *testing.T) {
	note := assettest.New("note", "text/plain", []byte("hello"))
	convo := resourcesConversation{handles: []resource.Handle{
		resource.NewHandle("r1", resource.NewFile(note)),
		resource.NewHandle("r2", resource.NewReadResult(note, "r1", time.Now(), optional.Uninitialized[int](), optional.Uninitialized[int]())),
	}}
	tool := &ResourceReadTool{gateway: &Gateway{assetStore: memstore.New()}}
	request, err := tool.PrepareToolRequest(context.Background(), &externaltool.CallRequest{
		Conversation: convo,
		Input:        serializable.NewMap(serializable.ObjectProperty{Key: "handle", Value: serializable.VString("r2")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := request.Perform(context.Background()); err != nil {
		t.Fatal(err)
	}
	result, err := request.Commit(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	reply, ok := result.Reply()
	if !ok || !reply.IsError || len(reply.Output) != 1 || !strings.Contains(fmt.Sprint(reply.Output[0]), "not a resource of this conversation") {
		t.Errorf("reply = %+v, want r2 refused as no resource of this conversation", reply)
	}
}
