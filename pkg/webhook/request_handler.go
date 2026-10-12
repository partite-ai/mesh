package webhook

import (
	"net/http"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

const WebhookHandlerMaxBodySizeBytes = 1 * 1024 * 1024 // 1 MB

// Script code shares the runtime's heap with the request, so it is kept
// small. A compiled component has its own memory.
const (
	WebhookHandlerMaxScriptSizeBytes    = 100 * 1024      // 100 KB
	WebhookHandlerMaxComponentSizeBytes = 5 * 1024 * 1024 // 5 MB
)

// MaxCodeSizeBytes is the largest code accepted for a handler of type
// handlerType.
func MaxCodeSizeBytes(handlerType configuration.WebhookHandlerType) int {
	if handlerType == configuration.WebhookHandlerTypeWasmComponent {
		return WebhookHandlerMaxComponentSizeBytes
	}
	return WebhookHandlerMaxScriptSizeBytes
}

type RequestHandler interface {
	HandleRequest(w http.ResponseWriter, request *http.Request, invokeWebhook func(serializable.Value) (conversation.Conversation, conversation.RequestID, error))
}
