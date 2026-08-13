package agent

import (
	"github.com/partite-ai/mesh/pkg/runtime/artifact"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

type Request struct {
	ModelSet            model.Set
	ConversationHistory []model.MessagePart
	Memory              memory.Store
	Tools               []*externaltool.Definition
	Artifacts           []artifact.Handle
	Interactor          Interactor
}
