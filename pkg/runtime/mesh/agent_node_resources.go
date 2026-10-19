package mesh

import (
	"context"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
)

// newToolDefinitions returns the definitions of the tools the agent wasn't
// offered before in this entry: neither in the first call's tool list,
// offered, nor defined in history.
func newToolDefinitions(history []model.MessagePart, offered []string, tools []*externaltool.Definition) []model.MessagePart {
	sent := make(map[string]bool, len(offered))
	for _, name := range offered {
		sent[name] = true
	}
	for _, part := range history {
		if def, ok := part.(model.ToolDefinitionPart); ok {
			sent[def.Name] = true
		}
	}
	var parts []model.MessagePart
	for _, def := range tools {
		if !sent[def.Name] {
			parts = append(parts, ToolDefinitionPart(def))
		}
	}
	return parts
}

// assetReader reads the assets of a conversation, for the encoders to show
// the content they hold.
func assetReader(convo conversation.Conversation) func(ctx context.Context, id string) (*resource.Content, error) {
	return func(ctx context.Context, id string) (*resource.Content, error) {
		stored, err := convo.GetAsset(ctx, id)
		if err != nil {
			return nil, err
		}
		data, err := asset.ReadAll(ctx, stored)
		if err != nil {
			return nil, err
		}
		content := &resource.Content{MimeType: stored.ContentType()}
		if resource.IsText(content.MimeType) {
			content.Text = string(data)
		} else {
			content.Blob = data
		}
		return content, nil
	}
}
