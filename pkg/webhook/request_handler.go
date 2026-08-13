package webhook

import (
	"net/http"

	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

const WebhookHandlerMaxBodySizeBytes = 1 * 1024 * 1024 // 1 MB
const WebhookHandlerMaxCodeSizeBytes = 5 * 1024 * 1024 // 5 MB

type RequestHandler interface {
	HandleRequest(w http.ResponseWriter, request *http.Request, invokeWebhook func(serializable.Value) (conversation.Conversation, conversation.RequestID, error))
}
