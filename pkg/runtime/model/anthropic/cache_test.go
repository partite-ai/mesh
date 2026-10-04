package anthropic

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type cacheMarkers struct {
	CacheControl *struct {
		Type string `json:"type"`
	} `json:"cache_control"`
	System []struct {
		CacheControl json.RawMessage `json:"cache_control"`
	} `json:"system"`
	Tools []struct {
		CacheControl json.RawMessage `json:"cache_control"`
	} `json:"tools"`
}

func markersOf(t *testing.T, parts ...model.MessagePart) cacheMarkers {
	t.Helper()
	var encoder partEncoder
	for _, part := range parts {
		part.EncodeMessagePart(&encoder)
	}
	params, err := encoder.CreateRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	var markers cacheMarkers
	if err := json.Unmarshal(body, &markers); err != nil {
		t.Fatal(err)
	}
	return markers
}

// The tools and system prompt end in a breakpoint of their own, and the
// request asks for the automatic one on the last block.
func TestCacheBreakpoints(t *testing.T) {
	markers := markersOf(t,
		toolPart("search"), toolPart("resize"),
		model.NewIdentityPart("You are helpful."),
		model.NewTaskInstructionsPart("Help."),
		model.NewUserMessagePart(serializable.VString("hello")),
	)
	if markers.CacheControl == nil || markers.CacheControl.Type != "ephemeral" {
		t.Errorf("top-level cache_control = %+v, want ephemeral", markers.CacheControl)
	}
	if len(markers.System) != 2 || markers.System[0].CacheControl != nil || string(markers.System[1].CacheControl) != `{"type":"ephemeral"}` {
		t.Errorf("system = %+v, want a breakpoint on the last block alone", markers.System)
	}
	for i, tool := range markers.Tools {
		if tool.CacheControl != nil {
			t.Errorf("tool %d has a breakpoint; the system prompt holds it", i)
		}
	}

	// With no system prompt, the last tool holds it.
	markers = markersOf(t, toolPart("search"), toolPart("resize"),
		model.NewUserMessagePart(serializable.VString("hello")))
	if len(markers.Tools) != 2 || markers.Tools[0].CacheControl != nil || string(markers.Tools[1].CacheControl) != `{"type":"ephemeral"}` {
		t.Errorf("tools = %+v, want a breakpoint on the last tool alone", markers.Tools)
	}
}
