package webhook

import (
	"net/http"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

const WebhookHandlerMaxBodySizeBytes = 1 * 1024 * 1024 // 1 MB

// A script shares the runtime's heap with the request, so it is kept small.
const WebhookHandlerMaxScriptSizeBytes = 100 * 1024 // 100 KB

type RequestHandler interface {
	HandleRequest(w http.ResponseWriter, request *http.Request, invokeWebhook func(serializable.Value) (conversation.Conversation, conversation.RequestID, error))
}
