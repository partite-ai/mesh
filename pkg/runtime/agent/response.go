package agent

import (
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type Response struct {
	SelectedActions     []*Action
	ConversationHistory []model.MessagePart
}

type Action struct {
	CallID      string
	ToolURL     *url.URL
	Input       serializable.VMap
	MessageType messagetype.MessageType
}
