package agent

import (
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

type Request struct {
	ModelSet            model.Set
	ConversationHistory []model.MessagePart

	Tools []*externaltool.Definition

	// Resources are the conversation's resources, by their handles. The
	// encoders show a resource where the prompt refers to it, and a tool call
	// that passes a handle is checked against them.
	Resources *model.Resources

	// Interactor sends what the agent writes to the user, and says whether the
	// user reads it. It is required.
	Interactor Interactor

	// ResponseTools end the turn: calling one sends the agent's answer to
	// whoever asked for the work. They are offered to the model alongside
	// Tools, and the agent also says in the prompt that calling one is how it
	// finishes.
	ResponseTools []*externaltool.Definition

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
