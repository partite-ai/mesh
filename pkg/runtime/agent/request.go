package agent

import (
	"github.com/partite-ai/mesh/pkg/runtime/artifact"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

type Request struct {
	ModelSet            model.Set
	ConversationHistory []model.MessagePart

	Tools      []*externaltool.Definition
	Artifacts  []artifact.Handle
	Interactor Interactor

	// ConversationTags are the tags of the conversation that this request
	// belongs to, and RequestTags the tags of the request itself.
	//
	// The bindings of the agent read them, such as the one that says whether a
	// tool is enabled: a tool of one team is offered to a request that carries
	// the tag of that team and to no other. [VarConversationTags],
	// [VarRequestTags] and [VarTags] are the names they read them under.
	ConversationTags []*conversation.Tag
	RequestTags      []*conversation.Tag
}
