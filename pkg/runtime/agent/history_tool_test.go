package agent

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// partsRecordingModel keeps the parts of the request it was sent and ends the
// turn with a call to done.
type partsRecordingModel struct {
	parts []model.MessagePart
}

func (m *partsRecordingModel) CountTokens(context.Context, []model.MessagePart) (int, error) {
	return 0, nil
}

func (m *partsRecordingModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	m.parts = request.Parts
	return []model.ModelResponsePart{toolCallPart{callID: "1", toolName: "done", input: serializable.NewMap()}}, nil
}

// A tool the history defines is offered where the history defines it, as it
// is defined now, and not at all while it is disabled.
func TestAToolTheHistoryDefinesIsOfferedThere(t *testing.T) {
	prompt := model.NewUserMessagePart(serializable.VString("hello"))
	m := &partsRecordingModel{}
	req := &Request{
		ConversationHistory: []model.MessagePart{
			prompt,
			model.NewToolDefinitionPart("resize", "as it was", nil),
			model.NewToolDefinitionPart("crop", "as it was", nil),
		},
		ModelSet: mockModelSet{model: m},
		Tools: []*externaltool.Definition{
			{Name: "search", Description: "search", URL: makeUrl("mcp://c/search"), Enabled: binding.Const(true)},
			{Name: "resize", Description: "as it is", URL: makeUrl("mcp://c/resize"), Enabled: binding.Const(true)},
			{Name: "crop", Description: "as it is", URL: makeUrl("mcp://c/crop"), Enabled: binding.Const(false)},
		},
		ResponseTools: []*externaltool.Definition{
			{Name: "done", URL: makeUrl("response-link:///done"), Enabled: binding.Const(true)},
		},
		Interactor: &mockInteractor{},
	}
	if _, err := NewAgent("a", "", nil, model.ComplexityMedium).HandleRequest(context.Background(), req); err != nil {
		t.Fatal(err)
	}

	var offered []string
	promptAt, resizeAt := -1, -1
	for i, part := range m.parts {
		if reflect.DeepEqual(part, prompt) {
			promptAt = i
		}
		if def, ok := part.(model.ToolDefinitionPart); ok {
			offered = append(offered, def.Name+": "+def.Description)
			if def.Name == "resize" {
				resizeAt = i
			}
		}
	}
	if got := strings.Join(offered, ", "); got != "search: search, done: , resize: as it is" {
		t.Errorf("offered = %q", got)
	}
	if resizeAt < promptAt {
		t.Errorf("resize is offered at %d, before the prompt at %d", resizeAt, promptAt)
	}
}
