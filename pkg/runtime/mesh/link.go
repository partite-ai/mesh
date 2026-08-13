package mesh

import (
	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type LinkID string

type ResponseDescription struct {
	Name        string
	Description string
	MessageType *serializable.TMap
}

type link struct {
	id               LinkID
	name             string
	description      string
	node             Node
	messageType      *serializable.TMap
	transfersControl bool
	responses        map[string]*ResponseDescription
	enabledBinding   binding.Binding[bool]
}
